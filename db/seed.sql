CREATE TABLE products (id bigserial PRIMARY KEY, name text NOT NULL, price numeric(10,2) NOT NULL);
INSERT INTO products(name, price) SELECT 'Product ' || g, round((random()*200+5)::numeric,2) FROM generate_series(1,1000) g;
CREATE TABLE orders (id bigserial PRIMARY KEY, customer_id bigint NOT NULL, product text NOT NULL, total numeric(10,2) NOT NULL, created_at timestamptz NOT NULL);
INSERT INTO orders(customer_id, product, total, created_at)
SELECT (random()*100000)::bigint, 'Product ' || (1+random()*999)::int, round((random()*200+5)::numeric,2), now() - random()*interval '365 days' FROM generate_series(1,30000000);
ANALYZE;
