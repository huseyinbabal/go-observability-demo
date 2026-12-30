# Sıfırdan Observability

Go, PostgreSQL ve Redis'ten oluşan küçük bir mağaza API'si. Metrik, log ve trace'lerini OpenTelemetry ile Collector'a gönderir; Prometheus, Loki ve Tempo saklar, Grafana gösterir. Sipariş endpoint'i bilerek yavaştır. Amaç, sebebini Grafana'dan bulmak.

```mermaid
flowchart LR
    K([k6]) --> A[shop-api]
    A --> R[(Redis)]
    A --> P[(PostgreSQL)]
    A -->|OTLP| C[OTel Collector]
    R -.->|metrik| C
    P -.->|metrik| C
    C -->|metrik| PR[Prometheus]
    C -->|log| L[Loki]
    C -->|trace| T[Tempo]
    T -->|service graph| PR
    PR --> G[Grafana]
    L --> G
    T --> G
```

## Gerekenler

- Docker ve Docker Compose
- Yük testi için [k6](https://grafana.com/docs/k6/latest/set-up/install-k6/)
- PostgreSQL 4 çekirdekle sınırlıdır. Docker'ın daha az çekirdeği varsa komutların başına `POSTGRES_CPUS=2` ekleyin.

## Çalıştırma

```bash
docker compose up -d --build --wait
```

İlk açılışta veritabanına 30 milyon sipariş yazılır, bu birkaç dakika sürebilir. Komut, her şey hazır olunca biter.

| Adres | Ne |
|---|---|
| <http://localhost:3000> | Grafana (`admin` / `admin`) |
| `localhost:8090/products/{id}` | Ürün, 1-1000 |
| `localhost:8090/customers/{id}/orders` | Müşterinin son 20 siparişi |

Port doluysa `GRAFANA_PORT=3300` veya `API_PORT=8091` ile değiştirin. Portlar yalnızca bu makineden açıktır. Şifreler demo içindir, gerçek sunucuda değiştirin.

## 1. Yük basın

```bash
k6 run load/load.js
```

Test dört dakika sürer: önce saniyede 25, sonra 45 istek. Index yokken sonunda `thresholds ... crossed` hatası verir, bu beklenen sonuçtur. `API_PORT` değiştirdiyseniz `-e URL=http://localhost:8091` ekleyin.

## 2. Yavaş isteği bulun

1. **Dashboards → Shop API**: Siparişlerin ortalama süresine, sonra p50 ve p99'a bakın.
2. **Explore → Tempo → Service Graph**: İsteğin hangi servislere gittiğini görün.
3. **Explore → Tempo → TraceQL**: Yavaş istekleri listeleyin.

   ```
   {resource.service.name="shop-api" && duration>250ms}
   ```

4. Bir trace açın. Zamanın hangi adımda geçtiği ve çalışan SQL orada yazar.
5. Aynı adımdan loglara geçin. Aynı trace ID'yi taşıyan log satırı, hangi müşteri olduğunu söyler.
6. **Dashboards → Go, PostgreSQL, Redis**: Bağlantı havuzuna ve PostgreSQL'in okuduğu blok sayısına bakın.

## 3. Düzeltin

`orders` tablosunda `customer_id` için index yok, PostgreSQL her seferinde bütün tabloyu okuyor. Yük sürerken index'i ekleyin ve grafikleri izleyin:

```bash
docker compose exec postgres psql -U shop -c \
  'CREATE INDEX CONCURRENTLY orders_customer_created ON orders (customer_id, created_at DESC)'
```

Yeni versiyonu yayınlayın. Grafana'daki "Version in production" değişir:

```bash
VERSION=1.4.3 docker compose up -d --build shop-api
```

Yavaş hâle dönmek için: `docker compose exec postgres psql -U shop -c 'DROP INDEX orders_customer_created'`

## 4. Sampling

Her trace'i saklamak yerine yavaş ve hatalı olanların hepsini, kalanların %10'unu saklayın:

```bash
COLLECTOR_CONFIG=collector-sampling.yaml docker compose up -d otel-collector
```

Karar Collector'da, trace bittikten sonra verilir. Metrikler bundan etkilenmez.

## Dosyalar

| Dosya | Ne |
|---|---|
| [`app/telemetry.go`](app/telemetry.go) | Trace, metrik ve log göndericileri |
| [`app/main.go`](app/main.go) | API; `otelhttp`, `otelpgx`, `redisotel` burada bağlanır |
| [`otel/collector.yaml`](otel/collector.yaml) | Verinin nereden alınıp nereye gönderildiği |
| [`otel/collector-sampling.yaml`](otel/collector-sampling.yaml) | Aynısı, tail sampling ile |
| [`tempo/tempo.yaml`](tempo/tempo.yaml) | Tempo ve service graph ayarı |
| [`grafana/`](grafana) | Veri kaynakları ve iki pano |
| [`db/seed.sql`](db/seed.sql) | Tablolar ve örnek veri |

`redisotel.WithDBStatement(false)` satırını silmeyin. Varsayılan ayar, cache'e yazılan veriyi trace'in içine koyar.

## Temizlik

```bash
docker compose down -v
```

`-v` bu projenin verisini de siler.
