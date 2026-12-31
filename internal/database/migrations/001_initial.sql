-- Standalone host, installed after the shared commerce baseline.
ALTER TABLE payment_attempts ADD COLUMN details jsonb DEFAULT '{}'::jsonb NOT NULL;

-- Functions

CREATE FUNCTION shop_uuid(s text) RETURNS uuid
    LANGUAGE sql IMMUTABLE STRICT
    AS $_$ SELECT CASE WHEN s ~ '^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$' THEN s::uuid ELSE md5('shop/'||s)::uuid END $_$;

-- Tables

CREATE TABLE audit_log (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    shop_id uuid NOT NULL,
    action text NOT NULL,
    target text NOT NULL,
    data jsonb,
    created_at timestamp with time zone DEFAULT now(),
    dashboard_actor text
);

CREATE TABLE buyers (
    shop text NOT NULL,
    id text NOT NULL,
    phone text,
    verified boolean DEFAULT false NOT NULL,
    password_hash text,
    commerce_id uuid DEFAULT gen_random_uuid() NOT NULL,
    shop_id uuid GENERATED ALWAYS AS (shop_uuid(shop)) STORED
);

CREATE TABLE challenges (
    shop text NOT NULL,
    id text NOT NULL,
    kind text NOT NULL,
    digest text NOT NULL,
    payload jsonb NOT NULL,
    expires timestamp with time zone NOT NULL,
    tries integer DEFAULT 0 NOT NULL
);

CREATE TABLE dashboard_instance (
    singleton boolean NOT NULL,
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    CONSTRAINT dashboard_instance_singleton_check CHECK (singleton)
);

CREATE TABLE dashboard_links (
    id text NOT NULL,
    shop text NOT NULL,
    platform text NOT NULL,
    base text NOT NULL,
    revision bigint NOT NULL,
    issuer_key text NOT NULL,
    state text NOT NULL,
    verifier text,
    attempts integer DEFAULT 0 NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    storefront boolean DEFAULT false NOT NULL,
    CONSTRAINT dashboard_links_state_check CHECK ((state = ANY (ARRAY['pending'::text, 'verified'::text, 'active'::text, 'revoked'::text])))
);

CREATE TABLE dashboard_requests (
    nonce text NOT NULL,
    link text NOT NULL,
    actor text NOT NULL,
    operation text NOT NULL,
    expires_at timestamp with time zone NOT NULL
);

CREATE TABLE dashboard_uploads (
    upload_id uuid NOT NULL,
    link text NOT NULL,
    actor text NOT NULL,
    expires_at timestamp with time zone NOT NULL
);

CREATE TABLE gateway_settings (
    shop_id uuid NOT NULL,
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    provider text NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    fingerprint text,
    mode text DEFAULT 'mock'::text NOT NULL,
    current boolean DEFAULT true NOT NULL
);

CREATE TABLE host_revisions (
    version integer NOT NULL,
    digest text NOT NULL
);

CREATE TABLE identities (
    shop text NOT NULL,
    issuer text NOT NULL,
    subject text NOT NULL,
    buyer text NOT NULL
);

CREATE TABLE imported_ids (
    shop text NOT NULL,
    entity text NOT NULL,
    original text NOT NULL,
    mapped uuid NOT NULL
);

CREATE TABLE jobs (
    shop text NOT NULL,
    id text NOT NULL,
    kind text NOT NULL,
    payload jsonb NOT NULL,
    due timestamp with time zone DEFAULT now() NOT NULL,
    tries integer DEFAULT 0 NOT NULL
);

CREATE TABLE refunds (
    shop text NOT NULL,
    id text NOT NULL,
    charge uuid NOT NULL,
    shop_id uuid GENERATED ALWAYS AS (shop_uuid(shop)) STORED,
    amount bigint NOT NULL,
    status text NOT NULL,
    outcome_id uuid DEFAULT gen_random_uuid() UNIQUE NOT NULL,
    settled_at timestamptz,
    CONSTRAINT refunds_state CHECK (status IN ('manual','new','unknown','failed','success') AND (status='success')=(settled_at IS NOT NULL)),
    CONSTRAINT refunds_amount_check CHECK ((amount > 0))
);

CREATE TABLE sessions (
    shop text NOT NULL,
    digest text NOT NULL,
    buyer text NOT NULL,
    expires timestamp with time zone NOT NULL,
    storefront_link text,
    storefront_host text,
    CONSTRAINT session_origin CHECK (((storefront_link IS NULL) = (storefront_host IS NULL)))
);

CREATE TABLE shops (
    id text NOT NULL,
    name text NOT NULL,
    settings jsonb DEFAULT '{}'::jsonb NOT NULL,
    commerce_id uuid GENERATED ALWAYS AS (shop_uuid(id)) STORED
);

-- Constraints

ALTER TABLE audit_log
    ADD CONSTRAINT audit_log_pkey PRIMARY KEY (id);

ALTER TABLE buyers
    ADD CONSTRAINT buyers_commerce_id_key UNIQUE (commerce_id);

ALTER TABLE buyers
    ADD CONSTRAINT buyers_pkey PRIMARY KEY (shop, id);

ALTER TABLE buyers
    ADD CONSTRAINT buyers_shop_id_commerce_id_key UNIQUE (shop_id, commerce_id);

ALTER TABLE buyers
    ADD CONSTRAINT buyers_shop_phone_key UNIQUE (shop, phone);

ALTER TABLE challenges
    ADD CONSTRAINT challenges_pkey PRIMARY KEY (shop, id);

ALTER TABLE dashboard_instance
    ADD CONSTRAINT dashboard_instance_pkey PRIMARY KEY (singleton);

ALTER TABLE dashboard_links
    ADD CONSTRAINT dashboard_links_pkey PRIMARY KEY (id);

ALTER TABLE dashboard_requests
    ADD CONSTRAINT dashboard_requests_pkey PRIMARY KEY (nonce);

ALTER TABLE dashboard_uploads
    ADD CONSTRAINT dashboard_uploads_pkey PRIMARY KEY (upload_id);

ALTER TABLE gateway_settings
    ADD CONSTRAINT gateway_settings_pkey PRIMARY KEY (shop_id, id);

ALTER TABLE host_revisions
    ADD CONSTRAINT host_revisions_pkey PRIMARY KEY (version);

ALTER TABLE identities
    ADD CONSTRAINT identities_pkey PRIMARY KEY (shop, issuer, subject);

ALTER TABLE imported_ids
    ADD CONSTRAINT imported_ids_entity_mapped_key UNIQUE (entity, mapped);

ALTER TABLE imported_ids
    ADD CONSTRAINT imported_ids_pkey PRIMARY KEY (shop, entity, original);

ALTER TABLE jobs
    ADD CONSTRAINT jobs_pkey PRIMARY KEY (shop, id);

ALTER TABLE refunds
    ADD CONSTRAINT refunds_pkey PRIMARY KEY (shop, id);

ALTER TABLE sessions
    ADD CONSTRAINT sessions_pkey PRIMARY KEY (shop, digest);

ALTER TABLE shops
    ADD CONSTRAINT shops_commerce_id_key UNIQUE (commerce_id);

ALTER TABLE shops
    ADD CONSTRAINT shops_pkey PRIMARY KEY (id);

-- Indexes

CREATE INDEX dashboard_expiry ON dashboard_requests (expires_at);

CREATE UNIQUE INDEX dashboard_shop_active ON dashboard_links (shop) WHERE (state = 'active'::text);

CREATE UNIQUE INDEX gateway_active ON gateway_settings (shop_id, provider) WHERE current;

CREATE INDEX jobs_due ON jobs (due);

-- Foreign keys

ALTER TABLE audit_log
    ADD CONSTRAINT audit_log_shop_id_fkey FOREIGN KEY (shop_id) REFERENCES shops(commerce_id);

ALTER TABLE buyers
    ADD CONSTRAINT buyers_shop_fkey FOREIGN KEY (shop) REFERENCES shops(id);

ALTER TABLE carts
    ADD CONSTRAINT carts_shop_id_user_id_fkey FOREIGN KEY (shop_id, user_id) REFERENCES buyers(shop_id, commerce_id);

ALTER TABLE challenges
    ADD CONSTRAINT challenges_shop_fkey FOREIGN KEY (shop) REFERENCES shops(id);

ALTER TABLE checkout_quotes
    ADD CONSTRAINT checkout_quotes_shop_id_user_id_fkey FOREIGN KEY (shop_id, user_id) REFERENCES buyers(shop_id, commerce_id);

ALTER TABLE dashboard_links
    ADD CONSTRAINT dashboard_links_shop_fkey FOREIGN KEY (shop) REFERENCES shops(id);

ALTER TABLE dashboard_requests
    ADD CONSTRAINT dashboard_requests_link_fkey FOREIGN KEY (link) REFERENCES dashboard_links(id);

ALTER TABLE dashboard_uploads
    ADD CONSTRAINT dashboard_uploads_link_fkey FOREIGN KEY (link) REFERENCES dashboard_links(id);

ALTER TABLE gateway_settings
    ADD CONSTRAINT gateway_settings_shop_id_fkey FOREIGN KEY (shop_id) REFERENCES shops(commerce_id);

ALTER TABLE identities
    ADD CONSTRAINT identities_shop_buyer_fkey FOREIGN KEY (shop, buyer) REFERENCES buyers(shop, id);

ALTER TABLE identities
    ADD CONSTRAINT identities_shop_fkey FOREIGN KEY (shop) REFERENCES shops(id);

ALTER TABLE imported_ids
    ADD CONSTRAINT imported_ids_shop_fkey FOREIGN KEY (shop) REFERENCES shops(id);

ALTER TABLE jobs
    ADD CONSTRAINT jobs_shop_fkey FOREIGN KEY (shop) REFERENCES shops(id);

ALTER TABLE media_objects
    ADD CONSTRAINT media_objects_shop_id_fkey FOREIGN KEY (shop_id) REFERENCES shops(commerce_id);

ALTER TABLE orders
    ADD CONSTRAINT orders_shop_id_buyer_user_id_fkey FOREIGN KEY (shop_id, buyer_user_id) REFERENCES buyers(shop_id, commerce_id);

ALTER TABLE payment_attempts
    ADD CONSTRAINT payment_attempts_shop_id_gateway_version_id_fkey FOREIGN KEY (shop_id, gateway_version_id) REFERENCES gateway_settings(shop_id, id);

ALTER TABLE products
    ADD CONSTRAINT products_shop_id_fkey FOREIGN KEY (shop_id) REFERENCES shops(commerce_id);

ALTER TABLE refunds
    ADD CONSTRAINT refunds_shop_fkey FOREIGN KEY (shop) REFERENCES shops(id);

ALTER TABLE refunds
    ADD CONSTRAINT refunds_shop_id_charge_fkey FOREIGN KEY (shop_id, charge) REFERENCES verified_charges(shop_id, id);

ALTER TABLE sessions
    ADD CONSTRAINT sessions_shop_buyer_fkey FOREIGN KEY (shop, buyer) REFERENCES buyers(shop, id);

ALTER TABLE sessions
    ADD CONSTRAINT sessions_shop_fkey FOREIGN KEY (shop) REFERENCES shops(id);

ALTER TABLE sessions
    ADD CONSTRAINT sessions_storefront_link_fkey FOREIGN KEY (storefront_link) REFERENCES dashboard_links(id);

ALTER TABLE shipping_settings
    ADD CONSTRAINT shipping_settings_shop_id_fkey FOREIGN KEY (shop_id) REFERENCES shops(commerce_id);

INSERT INTO shops(id,name,settings) VALUES(gen_random_uuid()::text,'Default',jsonb_build_object('initial',true));
INSERT INTO dashboard_instance(singleton) VALUES(true);

CREATE OR REPLACE VIEW settled_refunds AS
SELECT id,shop_id,order_id,payment_attempt_id,amount_irr,created_at FROM refund_outcomes
UNION ALL
SELECT f.outcome_id,f.shop_id,c.order_id,c.attempt_id,f.amount,f.settled_at
FROM refunds f JOIN verified_charges c ON (c.shop_id,c.id)=(f.shop_id,f.charge)
WHERE f.status='success';

-- Standalone SDK objects share the same shop byte budget as catalog media.
CREATE TABLE sdk_uploads (
 shop_id uuid NOT NULL REFERENCES shops(commerce_id),
 object_key text NOT NULL,
 size_bytes bigint NOT NULL CHECK (size_bytes>0),
 PRIMARY KEY (shop_id,object_key)
);
