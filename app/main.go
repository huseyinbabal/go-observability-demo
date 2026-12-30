package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/exaring/otelpgx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/extra/redisotel/v9"
	"github.com/redis/go-redis/v9"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// set at build time: -ldflags "-X main.version=1.4.2"
var version = "dev"

type server struct {
	db    *pgxpool.Pool
	cache *redis.Client
}

type order struct {
	ID        int64     `json:"id"`
	Product   string    `json:"product"`
	Total     float64   `json:"total"`
	CreatedAt time.Time `json:"created_at"`
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	shutdown, err := setupTelemetry(ctx)
	if err != nil {
		slog.Error("telemetry setup failed", "err", err)
		os.Exit(1)
	}

	cfg, err := pgxpool.ParseConfig(os.Getenv("DATABASE_URL"))
	if err != nil {
		slog.Error("bad DATABASE_URL", "err", err)
		os.Exit(1)
	}
	cfg.ConnConfig.Tracer = otelpgx.NewTracer()
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		slog.Error("db connect failed", "err", err)
		os.Exit(1)
	}
	defer db.Close()
	if err := otelpgx.RecordStats(db); err != nil {
		slog.Error("pool metrics failed", "err", err)
		os.Exit(1)
	}

	cache := redis.NewClient(&redis.Options{Addr: os.Getenv("REDIS_ADDR")})
	if err := redisotel.InstrumentTracing(cache, redisotel.WithDBStatement(false)); err != nil {
		slog.Error("redis tracing failed", "err", err)
		os.Exit(1)
	}

	s := &server{db: db, cache: cache}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /products/{id}", s.product)
	mux.HandleFunc("GET /customers/{id}/orders", s.orders)

	srv := &http.Server{Addr: ":8090", Handler: otelhttp.NewHandler(mux, "http")}
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(c)
	}()

	slog.Info("shop-api started", "version", version)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		slog.Error("server stopped", "err", err)
	}
	c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = shutdown(c)
}

func (s *server) product(w http.ResponseWriter, r *http.Request) {
	ctx, id := r.Context(), r.PathValue("id")
	key := "product:" + id
	if b, err := s.cache.Get(ctx, key).Bytes(); err == nil {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(b)
		return
	}
	var p struct {
		ID    int64   `json:"id"`
		Name  string  `json:"name"`
		Price float64 `json:"price"`
	}
	err := s.db.QueryRow(ctx, `SELECT id, name, price::float8 FROM products WHERE id = $1`, id).Scan(&p.ID, &p.Name, &p.Price)
	if errors.Is(err, pgx.ErrNoRows) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if err != nil {
		s.fail(w, r, "product query failed", err)
		return
	}
	b, _ := json.Marshal(p)
	s.cache.Set(ctx, key, b, 30*time.Second)
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(b)
}

func (s *server) orders(w http.ResponseWriter, r *http.Request) {
	ctx, id := r.Context(), r.PathValue("id")
	key := "orders:" + id
	if b, err := s.cache.Get(ctx, key).Bytes(); err == nil {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(b)
		return
	}
	start := time.Now()
	rows, err := s.db.Query(ctx, `SELECT id, product, total::float8, created_at FROM orders WHERE customer_id = $1 ORDER BY created_at DESC LIMIT 20`, id)
	if err != nil {
		s.fail(w, r, "orders query failed", err)
		return
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[order])
	if err != nil {
		s.fail(w, r, "orders query failed", err)
		return
	}
	if d := time.Since(start); d > 200*time.Millisecond {
		slog.WarnContext(ctx, "orders loaded slowly", "customer", id, "ms", d.Milliseconds())
	}
	b, _ := json.Marshal(list)
	s.cache.Set(ctx, key, b, 10*time.Second)
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(b)
}

func (s *server) fail(w http.ResponseWriter, r *http.Request, msg string, err error) {
	slog.ErrorContext(r.Context(), msg, "err", err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}
