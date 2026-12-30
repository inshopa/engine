CREATE TABLE dashboard_instance (singleton boolean PRIMARY KEY CHECK(singleton), id uuid NOT NULL DEFAULT gen_random_uuid());
INSERT INTO dashboard_instance(singleton) VALUES(true);
CREATE TABLE dashboard_links (
 id text PRIMARY KEY, shop text REFERENCES shops(id) NOT NULL, platform text NOT NULL,
 base text NOT NULL, revision bigint NOT NULL, issuer_key text NOT NULL,
 state text NOT NULL CHECK(state IN ('pending','verified','active','revoked')),
 verifier text, attempts int NOT NULL DEFAULT 0, expires_at timestamptz NOT NULL
);
CREATE UNIQUE INDEX dashboard_shop_active ON dashboard_links(shop) WHERE state='active';
CREATE TABLE dashboard_requests (
 nonce text PRIMARY KEY, link text NOT NULL REFERENCES dashboard_links(id), actor text NOT NULL,
 operation text NOT NULL, expires_at timestamptz NOT NULL
);
CREATE INDEX dashboard_expiry ON dashboard_requests(expires_at);
CREATE TABLE dashboard_uploads (
 upload_id uuid PRIMARY KEY, link text NOT NULL REFERENCES dashboard_links(id), actor text NOT NULL, expires_at timestamptz NOT NULL
);
ALTER TABLE audit_log ADD COLUMN dashboard_actor text;
