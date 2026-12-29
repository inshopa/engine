CREATE FUNCTION engine.shop_uuid(s text) RETURNS uuid IMMUTABLE STRICT LANGUAGE SQL AS $$ SELECT CASE WHEN s ~ '^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$' THEN s::uuid ELSE md5('shop/'||s)::uuid END $$;
-- Local identities are independent of platform accounts.
ALTER TABLE shops ADD COLUMN commerce_id uuid GENERATED ALWAYS AS (shop_uuid(id)) STORED UNIQUE;
ALTER TABLE buyers ADD COLUMN commerce_id uuid DEFAULT gen_random_uuid() NOT NULL UNIQUE;
ALTER TABLE buyers ADD COLUMN shop_id uuid GENERATED ALWAYS AS (shop_uuid(shop)) STORED;
ALTER TABLE buyers ADD UNIQUE(shop_id,commerce_id);
ALTER TABLE carts ADD FOREIGN KEY (shop_id,user_id) REFERENCES buyers(shop_id,commerce_id);
ALTER TABLE checkout_quotes ADD FOREIGN KEY (shop_id,user_id) REFERENCES buyers(shop_id,commerce_id);
ALTER TABLE orders ADD FOREIGN KEY (shop_id,buyer_user_id) REFERENCES buyers(shop_id,commerce_id);
ALTER TABLE products ADD FOREIGN KEY (shop_id) REFERENCES shops(commerce_id);
ALTER TABLE shipping_settings ADD FOREIGN KEY (shop_id) REFERENCES shops(commerce_id);
ALTER TABLE media_objects ADD FOREIGN KEY (shop_id) REFERENCES shops(commerce_id);
CREATE TABLE gateway_settings (
 shop_id uuid NOT NULL REFERENCES shops(commerce_id),
 id uuid NOT NULL DEFAULT gen_random_uuid(),
 provider text NOT NULL, enabled boolean NOT NULL DEFAULT true,
 created_at timestamptz NOT NULL DEFAULT now(),
 fingerprint text, mode text NOT NULL DEFAULT 'mock', current boolean NOT NULL DEFAULT true,
 PRIMARY KEY(shop_id,id)
);
CREATE UNIQUE INDEX gateway_active ON gateway_settings(shop_id,provider) WHERE current;
ALTER TABLE payment_attempts ADD FOREIGN KEY (shop_id,gateway_version_id) REFERENCES gateway_settings(shop_id,id);
ALTER TABLE payment_attempts ADD COLUMN details jsonb NOT NULL DEFAULT '{}';
CREATE TABLE refunds (
 shop text NOT NULL REFERENCES shops, id text NOT NULL, charge uuid NOT NULL,
 shop_id uuid GENERATED ALWAYS AS (shop_uuid(shop)) STORED,
 amount bigint NOT NULL CHECK(amount>0), status text NOT NULL, PRIMARY KEY(shop,id),
 FOREIGN KEY(shop_id,charge) REFERENCES verified_charges(shop_id,id)
);
CREATE TABLE audit_log (id uuid PRIMARY KEY DEFAULT gen_random_uuid(),shop_id uuid NOT NULL REFERENCES shops(commerce_id),action text NOT NULL,target text NOT NULL,data jsonb,created_at timestamptz DEFAULT now());
CREATE TABLE imported_ids(shop text NOT NULL REFERENCES shops,entity text NOT NULL,original text NOT NULL,mapped uuid NOT NULL,PRIMARY KEY(shop,entity,original),UNIQUE(entity,mapped));
