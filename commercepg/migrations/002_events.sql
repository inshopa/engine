CREATE TABLE commerce_events (
 id uuid PRIMARY KEY,
 shop_id uuid NOT NULL,
 kind text NOT NULL CHECK (kind IN ('order.paid','order.delivered','inventory.low')),
 resource_id uuid NOT NULL,
 occurrence uuid NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 destination text NOT NULL,
 attempts integer NOT NULL DEFAULT 0,
 due_at timestamptz NOT NULL DEFAULT now(),
 delivered_at timestamptz,
 UNIQUE(shop_id,kind,occurrence)
);
CREATE INDEX commerce_events_pending ON commerce_events(shop_id,due_at,id) WHERE delivered_at IS NULL;
