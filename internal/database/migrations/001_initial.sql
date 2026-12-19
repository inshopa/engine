CREATE SCHEMA engine;
SET LOCAL search_path = engine, pg_catalog;
CREATE TABLE shops (
 id text PRIMARY KEY, name text NOT NULL, settings jsonb NOT NULL DEFAULT '{}'
);
CREATE TABLE buyers (
 shop text NOT NULL REFERENCES shops, id text NOT NULL, phone text, verified boolean NOT NULL DEFAULT false,
 password_hash text, PRIMARY KEY(shop,id), UNIQUE(shop,phone)
);
CREATE TABLE identities (
 shop text NOT NULL REFERENCES shops, issuer text NOT NULL, subject text NOT NULL, buyer text NOT NULL,
 PRIMARY KEY(shop,issuer,subject), FOREIGN KEY(shop,buyer) REFERENCES buyers
);
CREATE TABLE sessions (
 shop text NOT NULL REFERENCES shops, digest text NOT NULL, buyer text NOT NULL, expires timestamptz NOT NULL,
 PRIMARY KEY(shop,digest), FOREIGN KEY(shop,buyer) REFERENCES buyers
);
CREATE TABLE challenges (
 shop text NOT NULL REFERENCES shops, id text NOT NULL, kind text NOT NULL, digest text NOT NULL, payload jsonb NOT NULL,
 expires timestamptz NOT NULL, tries int NOT NULL DEFAULT 0, PRIMARY KEY(shop,id)
);
CREATE TABLE products (
 shop text NOT NULL REFERENCES shops, id text NOT NULL, title text NOT NULL, published boolean NOT NULL DEFAULT false,
 media jsonb NOT NULL DEFAULT '[]', PRIMARY KEY(shop,id)
);
CREATE TABLE variants (
 shop text NOT NULL REFERENCES shops, id text NOT NULL, product text NOT NULL, title text NOT NULL,
 price bigint NOT NULL CHECK(price>0), stock int NOT NULL CHECK(stock>=0),
 reserved int NOT NULL DEFAULT 0 CHECK(reserved BETWEEN 0 AND stock),
 PRIMARY KEY(shop,id), FOREIGN KEY(shop,product) REFERENCES products
);
CREATE TABLE carts (
 shop text NOT NULL REFERENCES shops, buyer text NOT NULL, items jsonb NOT NULL,
 PRIMARY KEY(shop,buyer), FOREIGN KEY(shop,buyer) REFERENCES buyers
);
CREATE TABLE quotes (
 shop text NOT NULL REFERENCES shops, id text NOT NULL, buyer text NOT NULL, snapshot jsonb NOT NULL,
 expires timestamptz NOT NULL, PRIMARY KEY(shop,id), FOREIGN KEY(shop,buyer) REFERENCES buyers
);
CREATE TABLE orders (
 shop text NOT NULL REFERENCES shops, id text NOT NULL, buyer text NOT NULL, request_key text NOT NULL,
 quote text NOT NULL, snapshot jsonb NOT NULL, amount bigint NOT NULL CHECK(amount>0), status text NOT NULL,
 expires timestamptz NOT NULL, PRIMARY KEY(shop,id), UNIQUE(shop,buyer,request_key), UNIQUE(shop,quote),
 FOREIGN KEY(shop,buyer) REFERENCES buyers, FOREIGN KEY(shop,quote) REFERENCES quotes
);
CREATE TABLE attempts (
 shop text NOT NULL REFERENCES shops, id text NOT NULL, order_id text NOT NULL,
 provider text NOT NULL, status text NOT NULL, reference text, details jsonb NOT NULL DEFAULT '{}',
 PRIMARY KEY(shop,id), UNIQUE(shop,provider,reference), FOREIGN KEY(shop,order_id) REFERENCES orders
);
CREATE TABLE charges (
 shop text NOT NULL REFERENCES shops, id text NOT NULL, attempt text NOT NULL, amount bigint NOT NULL CHECK(amount>0),
 disposition text NOT NULL, PRIMARY KEY(shop,id), UNIQUE(shop,attempt), FOREIGN KEY(shop,attempt) REFERENCES attempts
);
CREATE TABLE refunds (
 shop text NOT NULL REFERENCES shops, id text NOT NULL, charge text NOT NULL,
 amount bigint NOT NULL CHECK(amount>0), status text NOT NULL, PRIMARY KEY(shop,id),
 FOREIGN KEY(shop,charge) REFERENCES charges
);
CREATE TABLE jobs (
 shop text NOT NULL REFERENCES shops, id text NOT NULL, kind text NOT NULL, payload jsonb NOT NULL,
 due timestamptz NOT NULL DEFAULT now(), tries int NOT NULL DEFAULT 0, PRIMARY KEY(shop,id)
);
CREATE INDEX jobs_due ON jobs(due);
