-- Commerce tables only. The host supplies external foreign keys.
CREATE TABLE cart_items (
    shop_id uuid NOT NULL,
    cart_id uuid NOT NULL,
    product_id uuid NOT NULL,
    variant_id uuid NOT NULL,
    quantity bigint NOT NULL,
    CONSTRAINT cart_items_quantity_check CHECK (((quantity >= 1) AND (quantity <= 999)))
);

CREATE TABLE carts (
    id uuid NOT NULL,
    user_id uuid NOT NULL,
    shop_id uuid NOT NULL,
    revision bigint DEFAULT 0 NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE checkout_quotes (
    id uuid NOT NULL,
    user_id uuid NOT NULL,
    shop_id uuid NOT NULL,
    fingerprint text NOT NULL,
    snapshot jsonb NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE inventory_reservations (
    id uuid NOT NULL,
    shop_id uuid NOT NULL,
    order_item_id uuid NOT NULL,
    variant_id uuid NOT NULL,
    quantity bigint NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    status text NOT NULL,
    CONSTRAINT inventory_reservations_quantity_check CHECK ((quantity > 0)),
    CONSTRAINT inventory_reservations_status_check CHECK ((status = ANY (ARRAY['held'::text, 'consumed'::text, 'released'::text])))
);

CREATE TABLE media_objects (
    id uuid NOT NULL,
    shop_id uuid NOT NULL,
    bytes bytea,
    content_type text NOT NULL,
    size_bytes bigint NOT NULL,
    width integer NOT NULL,
    height integer NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    provider text DEFAULT 'database_mock'::text NOT NULL,
    bucket text,
    object_key text,
    sha256 text,
    purpose text DEFAULT 'product'::text NOT NULL,
    CONSTRAINT media_objects_content_policy CHECK ((((purpose = ANY (ARRAY['product'::text, 'site_content_image'::text])) AND (content_type = 'image/jpeg'::text)) OR ((purpose = 'logo'::text) AND (content_type = 'image/png'::text) AND (width = height) AND (width <= 512) AND (size_bytes <= 2000000)) OR ((purpose = 'sharing_image'::text) AND (content_type = 'image/png'::text) AND (width > height) AND (width <= 1200) AND (height <= 630) AND (size_bytes <= 2000000)))),
    CONSTRAINT media_objects_height_check CHECK (((height >= 1) AND (height <= 1600))),
    CONSTRAINT media_objects_purpose_check CHECK ((purpose = ANY (ARRAY['product'::text, 'logo'::text, 'sharing_image'::text, 'site_content_image'::text]))),
    CONSTRAINT media_objects_storage_check CHECK (((size_bytes > 0) AND ((bytes IS NULL) OR (size_bytes = octet_length(bytes))) AND (((provider = 'database_mock'::text) AND (bytes IS NOT NULL) AND (bucket IS NULL) AND (object_key IS NULL) AND (sha256 IS NULL)) OR ((provider = 's3'::text) AND (length(bucket) > 0) AND (length(object_key) > 0) AND (sha256 ~ '^[0-9a-f]{64}$'::text) AND (bucket IS NOT NULL) AND (object_key IS NOT NULL) AND (sha256 IS NOT NULL))))),
    CONSTRAINT media_objects_width_check CHECK (((width >= 1) AND (width <= 1600)))
);

CREATE TABLE media_uploads (
    id uuid NOT NULL,
    shop_id uuid NOT NULL,
    product_id uuid NOT NULL,
    token_hash text NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    media_object_id uuid,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    CONSTRAINT media_uploads_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'uploaded'::text, 'attached'::text])))
);

CREATE TABLE option_values (
    id uuid NOT NULL,
    shop_id uuid NOT NULL,
    product_id uuid NOT NULL,
    option_id uuid NOT NULL,
    label text NOT NULL,
    "position" integer NOT NULL,
    CONSTRAINT option_values_label_check CHECK (((length(label) >= 1) AND (length(label) <= 80))),
    CONSTRAINT option_values_position_check CHECK (("position" >= 0))
);

CREATE TABLE order_items (
    id uuid NOT NULL,
    shop_id uuid NOT NULL,
    order_id uuid NOT NULL,
    product_id uuid NOT NULL,
    variant_id uuid NOT NULL,
    quantity bigint NOT NULL,
    unit_price_irr bigint NOT NULL,
    title text NOT NULL,
    sku text DEFAULT ''::text NOT NULL,
    options jsonb DEFAULT '{}'::jsonb NOT NULL,
    restocked_quantity bigint DEFAULT 0 NOT NULL,
    CONSTRAINT order_items_check CHECK (((restocked_quantity >= 0) AND (restocked_quantity <= quantity))),
    CONSTRAINT order_items_quantity_check CHECK ((quantity > 0)),
    CONSTRAINT order_items_unit_price_irr_check CHECK ((unit_price_irr > 0))
);

CREATE TABLE order_support_workflows (
    id uuid NOT NULL,
    shop_id uuid NOT NULL,
    order_id uuid NOT NULL,
    refund_request_id uuid NOT NULL,
    submitted_at timestamp with time zone DEFAULT now() NOT NULL,
    response_due_at timestamp with time zone DEFAULT (now() + '48:00:00'::interval) NOT NULL,
    escalation_due_at timestamp with time zone DEFAULT (now() + '72:00:00'::interval) NOT NULL,
    responded_at timestamp with time zone,
    response_overdue_at timestamp with time zone,
    escalated_at timestamp with time zone,
    resolved_at timestamp with time zone,
    CONSTRAINT order_support_workflows_check CHECK ((response_due_at = (submitted_at + '48:00:00'::interval))),
    CONSTRAINT order_support_workflows_check1 CHECK ((escalation_due_at = (submitted_at + '72:00:00'::interval)))
);

CREATE TABLE orders (
    id uuid NOT NULL,
    shop_id uuid NOT NULL,
    buyer_user_id uuid NOT NULL,
    checkout_idempotency_key text NOT NULL,
    request_hash text NOT NULL,
    quote_id uuid NOT NULL,
    buyer_snapshot jsonb NOT NULL,
    quote_snapshot jsonb NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    fulfillment_status text DEFAULT 'pending'::text NOT NULL,
    tracking text DEFAULT ''::text NOT NULL,
    total_irr bigint NOT NULL,
    shipping_irr bigint NOT NULL,
    accepted_payment_attempt_id uuid,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    shipment_hold boolean DEFAULT false NOT NULL,
    CONSTRAINT orders_fulfillment_status_check CHECK ((fulfillment_status = ANY (ARRAY['pending'::text, 'processing'::text, 'shipped'::text, 'delivered'::text]))),
    CONSTRAINT orders_shipping_irr_check CHECK ((shipping_irr >= 0)),
    CONSTRAINT orders_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'paid'::text, 'cancelled'::text, 'expired'::text, 'resolution'::text]))),
    CONSTRAINT orders_total_irr_check CHECK ((total_irr > 0))
);

CREATE TABLE payment_attempts (
    id uuid NOT NULL,
    shop_id uuid NOT NULL,
    order_id uuid NOT NULL,
    gateway_version_id uuid NOT NULL,
    original_host text NOT NULL,
    expected_amount_irr bigint NOT NULL,
    idempotency_key text NOT NULL,
    status text NOT NULL,
    provider_reference text,
    verified_at timestamp with time zone,
    initiated_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    provider_mode text DEFAULT 'mock'::text NOT NULL,
    callback_url text DEFAULT ''::text NOT NULL,
    domain_binding_id uuid,
    provider text NOT NULL,
    bank_order_id bigint,
    saman_ref_num text,
    mellat_sale_reference_id bigint,
    payping_candidates bigint[] NOT NULL DEFAULT '{}' CHECK (cardinality(payping_candidates)=0 OR (provider='payping' AND 0 < ALL(payping_candidates) AND array_position(payping_candidates,NULL) IS NULL)),
    digipay_ticket text,
    redirect_url text,
    CONSTRAINT gateway_redirect_pair CHECK ((((provider = 'digipay'::text) AND (((digipay_ticket IS NULL) AND (redirect_url IS NULL)) OR ((digipay_ticket IS NOT NULL) AND (btrim(digipay_ticket) <> ''::text) AND (redirect_url IS NOT NULL) AND (btrim(redirect_url) <> ''::text)))) OR ((provider = ANY (ARRAY['torobpay'::text, 'snapppay'::text])) AND (digipay_ticket IS NULL) AND (((provider_reference IS NULL) AND (redirect_url IS NULL)) OR ((provider_reference IS NOT NULL) AND (btrim(provider_reference) <> ''::text) AND (redirect_url IS NOT NULL) AND (btrim(redirect_url) <> ''::text)))) OR ((provider <> ALL (ARRAY['digipay'::text, 'torobpay'::text, 'snapppay'::text])) AND (digipay_ticket IS NULL) AND (redirect_url IS NULL)))),
    CONSTRAINT payment_attempts_bank_order_id_check CHECK ((((provider = ANY (ARRAY['parsian'::text, 'sadad'::text, 'pasargad'::text, 'saman'::text, 'behpardakht'::text, 'irankish'::text])) AND (bank_order_id IS NOT NULL) AND (bank_order_id > 0)) OR ((provider <> ALL (ARRAY['parsian'::text, 'sadad'::text, 'pasargad'::text, 'saman'::text, 'behpardakht'::text, 'irankish'::text])) AND (bank_order_id IS NULL)))),
    CONSTRAINT payment_attempts_domain_binding_scope CHECK (((domain_binding_id IS NULL) OR ((shop_id IS NOT NULL) AND (original_host IS NOT NULL)))),
    CONSTRAINT payment_attempts_expected_amount_irr_check CHECK ((expected_amount_irr > 0)),
    CONSTRAINT payment_attempts_mellat_sale_reference_check CHECK (((mellat_sale_reference_id IS NULL) OR ((provider = 'behpardakht'::text) AND (mellat_sale_reference_id > 0)))),
    CONSTRAINT payment_attempts_provider_mode_check CHECK ((provider_mode = ANY (ARRAY['custom'::text, 'custom_sandbox'::text, 'mock'::text, 'zibal_sandbox'::text, 'zibal'::text, 'bale_test'::text, 'bale'::text, 'zarinpal_sandbox'::text, 'zarinpal'::text, 'payping'::text, 'parsian'::text, 'sadad'::text, 'pasargad'::text, 'saman'::text, 'behpardakht'::text, 'irankish'::text, 'digipay'::text, 'torobpay'::text, 'snapppay_stage'::text, 'snapppay'::text]))),
    CONSTRAINT payment_attempts_saman_ref_num_check CHECK (((saman_ref_num IS NULL) OR ((provider = 'saman'::text) AND (length(btrim(saman_ref_num)) > 0)))),
    CONSTRAINT payment_attempts_status_check CHECK ((status = ANY (ARRAY['initiating'::text, 'pending'::text, 'unknown'::text, 'failed'::text, 'verified'::text]))),
    CONSTRAINT payment_callback_required CHECK (((provider_mode <> ALL (ARRAY['zibal'::text, 'zibal_sandbox'::text, 'zarinpal'::text, 'zarinpal_sandbox'::text, 'payping'::text, 'parsian'::text, 'sadad'::text, 'pasargad'::text, 'saman'::text, 'behpardakht'::text, 'irankish'::text, 'digipay'::text, 'torobpay'::text, 'snapppay_stage'::text, 'snapppay'::text])) OR (callback_url <> ''::text)))
);

CREATE SEQUENCE payment_attempt_bank_order_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

CREATE TABLE product_images (
    id uuid NOT NULL,
    shop_id uuid NOT NULL,
    product_id uuid NOT NULL,
    media_object_id uuid NOT NULL,
    "position" integer DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    alt_text text DEFAULT ''::text NOT NULL,
    CONSTRAINT product_images_alt_text_check CHECK ((length(alt_text) <= 500)),
    CONSTRAINT product_images_position_check CHECK (("position" >= 0))
);

CREATE TABLE product_options (
    id uuid NOT NULL,
    shop_id uuid NOT NULL,
    product_id uuid NOT NULL,
    label text NOT NULL,
    "position" integer NOT NULL,
    CONSTRAINT product_options_label_check CHECK (((length(label) >= 1) AND (length(label) <= 80))),
    CONSTRAINT product_options_position_check CHECK (("position" >= 0))
);

CREATE TABLE product_simple_conversions (
    shop_id uuid NOT NULL,
    product_id uuid NOT NULL,
    idempotency_key text NOT NULL,
    request_hash text NOT NULL,
    default_variant_id uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT product_simple_conversions_idempotency_key_check CHECK (((length(idempotency_key) >= 8) AND (length(idempotency_key) <= 128)))
);

CREATE TABLE product_variants (
    id uuid NOT NULL,
    shop_id uuid NOT NULL,
    product_id uuid NOT NULL,
    sku text,
    combination_key text NOT NULL,
    price_irr bigint NOT NULL,
    stock_available bigint NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT product_variants_price_irr_check CHECK (((price_irr >= 0) AND (price_irr <= '1000000000000'::bigint))),
    CONSTRAINT product_variants_sku_check CHECK ((length(sku) <= 120)),
    CONSTRAINT product_variants_status_check CHECK ((status = ANY (ARRAY['active'::text, 'archived'::text]))),
    CONSTRAINT product_variants_stock_available_check CHECK ((stock_available >= 0))
);

CREATE TABLE products (
    id uuid NOT NULL,
    shop_id uuid NOT NULL,
    title text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    status text DEFAULT 'draft'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    variant_mode text DEFAULT 'simple'::text NOT NULL,
    featured_weight smallint DEFAULT 0 NOT NULL,
    digipay_brand text,
    digipay_product_type smallint,
    snapppay_category text,
    snapppay_commission_type integer,
    seo_title text DEFAULT ''::text NOT NULL,
    seo_description text DEFAULT ''::text NOT NULL,
    content text DEFAULT ''::text NOT NULL,
    CONSTRAINT products_content_length CHECK (((length(content) + regexp_count(content, '[\U00010000-\U0010FFFF]'::text)) <= 20000)),
    CONSTRAINT products_digipay_brand_check CHECK (((digipay_brand IS NULL) OR (btrim(digipay_brand) <> ''::text))),
    CONSTRAINT products_digipay_product_type_check CHECK ((digipay_product_type = ANY (ARRAY[1, 2, 3, 4]))),
    CONSTRAINT products_featured_weight_check CHECK (((featured_weight >= 0) AND (featured_weight <= 100))),
    CONSTRAINT products_introduction_length CHECK (((length(description) + regexp_count(description, '[\U00010000-\U0010FFFF]'::text)) <= 500)),
    CONSTRAINT products_seo_description_check CHECK ((length(seo_description) <= 320)),
    CONSTRAINT products_seo_title_check CHECK ((length(seo_title) <= 200)),
    CONSTRAINT products_snapppay_category_check CHECK (((char_length(btrim(snapppay_category)) >= 1) AND (char_length(btrim(snapppay_category)) <= 200))),
    CONSTRAINT products_snapppay_commission_type_check CHECK ((snapppay_commission_type > 0)),
    CONSTRAINT products_status_check CHECK ((status = ANY (ARRAY['draft'::text, 'published'::text, 'archived'::text]))),
    CONSTRAINT products_title_check CHECK (((length(title) >= 1) AND (length(title) <= 200))),
    CONSTRAINT products_variant_mode_check CHECK ((variant_mode = ANY (ARRAY['simple'::text, 'choices'::text])))
);

CREATE TABLE refund_outcomes (
    id uuid NOT NULL,
    shop_id uuid NOT NULL,
    order_id uuid NOT NULL,
    refund_request_id uuid NOT NULL,
    payment_attempt_id uuid NOT NULL,
    actor_id uuid NOT NULL,
    amount_irr bigint NOT NULL,
    external_namespace text NOT NULL,
    external_reference text NOT NULL,
    idempotency_key text NOT NULL,
    request_hash text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT refund_outcomes_amount_irr_check CHECK ((amount_irr > 0)),
    CONSTRAINT refund_outcomes_external_namespace_check CHECK (((length(external_namespace) >= 3) AND (length(external_namespace) <= 100))),
    CONSTRAINT refund_outcomes_external_reference_check CHECK (((length(external_reference) >= 3) AND (length(external_reference) <= 200))),
    CONSTRAINT refund_outcomes_idempotency_key_check CHECK (((length(idempotency_key) >= 8) AND (length(idempotency_key) <= 128)))
);

CREATE TABLE refund_requests (
    id uuid NOT NULL,
    shop_id uuid NOT NULL,
    order_id uuid NOT NULL,
    payment_attempt_id uuid NOT NULL,
    buyer_user_id uuid NOT NULL,
    idempotency_key text NOT NULL,
    request_hash text NOT NULL,
    requested_amount_irr bigint NOT NULL,
    approved_amount_irr bigint DEFAULT 0 NOT NULL,
    returned_amount_irr bigint DEFAULT 0 NOT NULL,
    reason text NOT NULL,
    seller_response text DEFAULT ''::text NOT NULL,
    status text DEFAULT 'requested'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    kind text DEFAULT 'refund'::text NOT NULL,
    CONSTRAINT refund_requests_check CHECK (((approved_amount_irr >= 0) AND (approved_amount_irr <= requested_amount_irr))),
    CONSTRAINT refund_requests_check1 CHECK (((returned_amount_irr >= 0) AND (returned_amount_irr <= approved_amount_irr))),
    CONSTRAINT refund_requests_idempotency_key_check CHECK (((length(idempotency_key) >= 8) AND (length(idempotency_key) <= 128))),
    CONSTRAINT refund_requests_kind_check CHECK ((kind = ANY (ARRAY['refund'::text, 'cancellation'::text]))),
    CONSTRAINT refund_requests_reason_check CHECK (((length(reason) >= 3) AND (length(reason) <= 2000))),
    CONSTRAINT refund_requests_requested_amount_irr_check CHECK ((requested_amount_irr > 0)),
    CONSTRAINT refund_requests_status_check CHECK ((status = ANY (ARRAY['requested'::text, 'approved'::text, 'rejected'::text, 'completed'::text, 'withdrawn'::text])))
);

CREATE TABLE refund_stock_adjustments (
    id uuid NOT NULL,
    shop_id uuid NOT NULL,
    order_id uuid NOT NULL,
    outcome_id uuid NOT NULL,
    order_item_id uuid NOT NULL,
    variant_id uuid NOT NULL,
    quantity bigint NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT refund_stock_adjustments_quantity_check CHECK ((quantity > 0))
);

CREATE TABLE shipping_settings (
    shop_id uuid NOT NULL,
    origin_province text NOT NULL,
    origin_city text NOT NULL,
    coverage text NOT NULL,
    local_fee_irr bigint NOT NULL,
    other_fee_irr bigint NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT shipping_settings_coverage_check CHECK ((coverage = ANY (ARRAY['local'::text, 'iran'::text]))),
    CONSTRAINT shipping_settings_local_fee_irr_check CHECK (((local_fee_irr >= 0) AND (local_fee_irr <= '1000000000000'::bigint))),
    CONSTRAINT shipping_settings_other_fee_irr_check CHECK (((other_fee_irr >= 0) AND (other_fee_irr <= '1000000000000'::bigint)))
);

CREATE TABLE stock_alert_events (
    id uuid NOT NULL,
    shop_id uuid NOT NULL,
    variant_id uuid NOT NULL,
    episode bigint NOT NULL,
    available bigint NOT NULL,
    threshold bigint NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    read_at timestamp with time zone,
    CONSTRAINT stock_alert_events_available_check CHECK ((available >= 0)),
    CONSTRAINT stock_alert_events_episode_check CHECK ((episode > 0)),
    CONSTRAINT stock_alert_events_threshold_check CHECK ((threshold >= 0))
);

CREATE TABLE stock_alert_rules (
    shop_id uuid NOT NULL,
    variant_id uuid NOT NULL,
    threshold bigint NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    is_low boolean DEFAULT false NOT NULL,
    episode bigint DEFAULT 0 NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT stock_alert_rules_episode_check CHECK ((episode >= 0)),
    CONSTRAINT stock_alert_rules_threshold_check CHECK ((threshold >= 0))
);

CREATE TABLE variant_option_values (
    shop_id uuid NOT NULL,
    product_id uuid NOT NULL,
    variant_id uuid NOT NULL,
    option_id uuid NOT NULL,
    value_id uuid NOT NULL
);

CREATE TABLE verified_charges (
    id uuid NOT NULL,
    shop_id uuid NOT NULL,
    order_id uuid NOT NULL,
    attempt_id uuid NOT NULL,
    provider_reference text NOT NULL,
    amount_irr bigint NOT NULL,
    disposition text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    provider text NOT NULL,
    CONSTRAINT verified_charges_amount_irr_check CHECK ((amount_irr > 0)),
    CONSTRAINT verified_charges_disposition_check CHECK ((disposition = ANY (ARRAY['accepted'::text, 'cancelled'::text, 'stock_unavailable'::text, 'extra'::text])))
);

ALTER TABLE cart_items
    ADD CONSTRAINT cart_items_pkey PRIMARY KEY (cart_id, variant_id);

ALTER TABLE carts
    ADD CONSTRAINT carts_pkey PRIMARY KEY (id);

ALTER TABLE carts
    ADD CONSTRAINT carts_shop_id_id_key UNIQUE (shop_id, id);

ALTER TABLE carts
    ADD CONSTRAINT carts_user_id_shop_id_key UNIQUE (user_id, shop_id);

ALTER TABLE checkout_quotes
    ADD CONSTRAINT checkout_quotes_pkey PRIMARY KEY (id);

ALTER TABLE checkout_quotes
    ADD CONSTRAINT checkout_quotes_shop_id_id_key UNIQUE (shop_id, id);

ALTER TABLE inventory_reservations
    ADD CONSTRAINT inventory_reservations_order_item_id_key UNIQUE (order_item_id);

ALTER TABLE inventory_reservations
    ADD CONSTRAINT inventory_reservations_pkey PRIMARY KEY (id);

ALTER TABLE media_objects
    ADD CONSTRAINT media_objects_pkey PRIMARY KEY (id);

ALTER TABLE media_objects
    ADD CONSTRAINT media_objects_shop_id_id_key UNIQUE (shop_id, id);

ALTER TABLE media_objects
    ADD CONSTRAINT media_objects_shop_id_id_purpose_key UNIQUE (shop_id, id, purpose);

ALTER TABLE media_uploads
    ADD CONSTRAINT media_uploads_pkey PRIMARY KEY (id);

ALTER TABLE media_uploads
    ADD CONSTRAINT media_uploads_token_hash_key UNIQUE (token_hash);

ALTER TABLE option_values
    ADD CONSTRAINT option_values_pkey PRIMARY KEY (id);

ALTER TABLE option_values
    ADD CONSTRAINT option_values_shop_id_product_id_option_id_id_key UNIQUE (shop_id, product_id, option_id, id);

ALTER TABLE option_values
    ADD CONSTRAINT option_values_shop_id_product_id_option_id_label_key UNIQUE (shop_id, product_id, option_id, label);

ALTER TABLE order_items
    ADD CONSTRAINT order_items_pkey PRIMARY KEY (id);

ALTER TABLE order_items
    ADD CONSTRAINT order_items_same_order_identity UNIQUE (shop_id, order_id, id);

ALTER TABLE order_items
    ADD CONSTRAINT order_items_shop_id_id_key UNIQUE (shop_id, id);

ALTER TABLE order_items
    ADD CONSTRAINT order_items_shop_id_id_variant_id_key UNIQUE (shop_id, id, variant_id);

ALTER TABLE order_support_workflows
    ADD CONSTRAINT order_support_workflows_pkey PRIMARY KEY (id);

ALTER TABLE order_support_workflows
    ADD CONSTRAINT order_support_workflows_refund_request_id_key UNIQUE (refund_request_id);

ALTER TABLE orders
    ADD CONSTRAINT orders_buyer_identity UNIQUE (id, buyer_user_id);

ALTER TABLE orders
    ADD CONSTRAINT orders_buyer_user_id_shop_id_checkout_idempotency_key_key UNIQUE (buyer_user_id, shop_id, checkout_idempotency_key);

ALTER TABLE orders
    ADD CONSTRAINT orders_pkey PRIMARY KEY (id);

ALTER TABLE orders
    ADD CONSTRAINT orders_shop_id_id_key UNIQUE (shop_id, id);

ALTER TABLE payment_attempts
    ADD CONSTRAINT payment_attempts_id_provider_provider_reference_key UNIQUE (id, provider, provider_reference);

ALTER TABLE payment_attempts
    ADD CONSTRAINT payment_attempts_order_id_idempotency_key_key UNIQUE (order_id, idempotency_key);

ALTER TABLE payment_attempts
    ADD CONSTRAINT payment_attempts_pkey PRIMARY KEY (id);

ALTER TABLE payment_attempts
    ADD CONSTRAINT payment_attempts_provider_provider_reference_key UNIQUE (provider, provider_reference);

ALTER TABLE payment_attempts
    ADD CONSTRAINT payment_attempts_shop_id_id_key UNIQUE (shop_id, id);

ALTER TABLE payment_attempts
    ADD CONSTRAINT payment_attempts_shop_id_order_id_id_key UNIQUE (shop_id, order_id, id);

ALTER TABLE product_images
    ADD CONSTRAINT product_images_media_object_id_key UNIQUE (media_object_id);

ALTER TABLE product_images
    ADD CONSTRAINT product_images_pkey PRIMARY KEY (id);

ALTER TABLE product_options
    ADD CONSTRAINT product_options_pkey PRIMARY KEY (id);

ALTER TABLE product_options
    ADD CONSTRAINT product_options_shop_id_product_id_id_key UNIQUE (shop_id, product_id, id);

ALTER TABLE product_options
    ADD CONSTRAINT product_options_shop_id_product_id_label_key UNIQUE (shop_id, product_id, label);

ALTER TABLE product_simple_conversions
    ADD CONSTRAINT product_simple_conversions_pkey PRIMARY KEY (shop_id, product_id, idempotency_key);

ALTER TABLE product_variants
    ADD CONSTRAINT product_variants_pkey PRIMARY KEY (id);

ALTER TABLE product_variants
    ADD CONSTRAINT product_variants_shop_id_id_key UNIQUE (shop_id, id);

ALTER TABLE product_variants
    ADD CONSTRAINT product_variants_shop_id_product_id_combination_key_key UNIQUE (shop_id, product_id, combination_key);

ALTER TABLE product_variants
    ADD CONSTRAINT product_variants_shop_id_product_id_id_key UNIQUE (shop_id, product_id, id);

ALTER TABLE products
    ADD CONSTRAINT products_pkey PRIMARY KEY (id);

ALTER TABLE products
    ADD CONSTRAINT products_shop_id_id_key UNIQUE (shop_id, id);

ALTER TABLE refund_outcomes
    ADD CONSTRAINT refund_outcomes_pkey PRIMARY KEY (id);

ALTER TABLE refund_outcomes
    ADD CONSTRAINT refund_outcomes_shop_id_external_namespace_external_referen_key UNIQUE (shop_id, external_namespace, external_reference);

ALTER TABLE refund_outcomes
    ADD CONSTRAINT refund_outcomes_shop_id_idempotency_key_key UNIQUE (shop_id, idempotency_key);

ALTER TABLE refund_outcomes
    ADD CONSTRAINT refund_outcomes_shop_id_order_id_id_key UNIQUE (shop_id, order_id, id);

ALTER TABLE refund_requests
    ADD CONSTRAINT refund_requests_buyer_user_id_order_id_idempotency_key_key UNIQUE (buyer_user_id, order_id, idempotency_key);

ALTER TABLE refund_requests
    ADD CONSTRAINT refund_requests_pkey PRIMARY KEY (id);

ALTER TABLE refund_requests
    ADD CONSTRAINT refund_requests_shop_id_id_key UNIQUE (shop_id, id);

ALTER TABLE refund_requests
    ADD CONSTRAINT refund_requests_shop_id_order_id_id_key UNIQUE (shop_id, order_id, id);

ALTER TABLE refund_requests
    ADD CONSTRAINT refund_requests_shop_id_order_id_id_payment_attempt_id_key UNIQUE (shop_id, order_id, id, payment_attempt_id);

ALTER TABLE refund_stock_adjustments
    ADD CONSTRAINT refund_stock_adjustments_outcome_id_order_item_id_key UNIQUE (outcome_id, order_item_id);

ALTER TABLE refund_stock_adjustments
    ADD CONSTRAINT refund_stock_adjustments_pkey PRIMARY KEY (id);

ALTER TABLE shipping_settings
    ADD CONSTRAINT shipping_settings_pkey PRIMARY KEY (shop_id);

ALTER TABLE stock_alert_events
    ADD CONSTRAINT stock_alert_events_pkey PRIMARY KEY (id);

ALTER TABLE stock_alert_events
    ADD CONSTRAINT stock_alert_events_shop_id_variant_id_episode_key UNIQUE (shop_id, variant_id, episode);

ALTER TABLE stock_alert_rules
    ADD CONSTRAINT stock_alert_rules_pkey PRIMARY KEY (shop_id, variant_id);

ALTER TABLE variant_option_values
    ADD CONSTRAINT variant_option_values_pkey PRIMARY KEY (variant_id, option_id);

ALTER TABLE verified_charges
    ADD CONSTRAINT verified_charges_attempt_id_key UNIQUE (attempt_id);

ALTER TABLE verified_charges
    ADD CONSTRAINT verified_charges_pkey PRIMARY KEY (id);

ALTER TABLE verified_charges
    ADD CONSTRAINT verified_charges_provider_provider_reference_key UNIQUE (provider, provider_reference);

ALTER TABLE verified_charges
    ADD CONSTRAINT verified_charges_shop_id_id_key UNIQUE (shop_id, id);

CREATE UNIQUE INDEX media_objects_s3_location_idx ON media_objects (bucket, object_key) WHERE (provider = 's3'::text);

CREATE INDEX media_uploads_expiry_idx ON media_uploads (expires_at) WHERE (status <> 'attached'::text);

CREATE UNIQUE INDEX one_accepted_charge_per_order ON verified_charges (order_id) WHERE (disposition = 'accepted'::text);

CREATE INDEX order_items_order ON order_items (order_id);

CREATE INDEX order_support_workflows_due_idx ON order_support_workflows (escalation_due_at) WHERE (resolved_at IS NULL);

CREATE INDEX orders_buyer_created ON orders (buyer_user_id, created_at DESC);

CREATE INDEX orders_shop_created ON orders (shop_id, created_at DESC);

CREATE UNIQUE INDEX payment_attempts_bank_order_id_key ON payment_attempts (bank_order_id) WHERE (bank_order_id IS NOT NULL);

CREATE INDEX payment_attempts_domain_binding_idx ON payment_attempts (domain_binding_id);

CREATE INDEX payment_attempts_pending ON payment_attempts (created_at) WHERE (status = ANY (ARRAY['initiating'::text, 'pending'::text, 'unknown'::text]));

CREATE UNIQUE INDEX payment_attempts_saman_ref_num_key ON payment_attempts (saman_ref_num) WHERE (saman_ref_num IS NOT NULL);

CREATE INDEX product_images_product_idx ON product_images (shop_id, product_id, "position", id);

CREATE INDEX products_shop_idx ON products (shop_id, created_at, id);

CREATE INDEX refund_outcomes_attempt_idx ON refund_outcomes (payment_attempt_id);

CREATE UNIQUE INDEX refund_requests_active_attempt_idx ON refund_requests (payment_attempt_id) WHERE (status = ANY (ARRAY['requested'::text, 'approved'::text]));

CREATE INDEX refund_requests_shop_created_idx ON refund_requests (shop_id, created_at);

CREATE INDEX refund_stock_adjustments_item_idx ON refund_stock_adjustments (order_item_id);

CREATE INDEX reservations_expiry ON inventory_reservations (expires_at) WHERE (status = 'held'::text);

CREATE INDEX stock_alert_events_expiry ON stock_alert_events (created_at, id);

CREATE INDEX stock_alert_events_shop ON stock_alert_events (shop_id, created_at DESC, id DESC);

CREATE INDEX stock_alert_events_unread ON stock_alert_events (shop_id, created_at DESC, id DESC) WHERE (read_at IS NULL);

CREATE UNIQUE INDEX variant_sku_idx ON product_variants (shop_id, sku) WHERE (sku IS NOT NULL);

CREATE INDEX variants_product_idx ON product_variants (shop_id, product_id);

ALTER TABLE orders
    ADD CONSTRAINT accepted_payment_same_order FOREIGN KEY (shop_id, id, accepted_payment_attempt_id) REFERENCES payment_attempts(shop_id, order_id, id);

ALTER TABLE cart_items
    ADD CONSTRAINT cart_items_shop_id_cart_id_fkey FOREIGN KEY (shop_id, cart_id) REFERENCES carts(shop_id, id);

ALTER TABLE cart_items
    ADD CONSTRAINT cart_items_shop_id_product_id_variant_id_fkey FOREIGN KEY (shop_id, product_id, variant_id) REFERENCES product_variants(shop_id, product_id, id);

ALTER TABLE inventory_reservations
    ADD CONSTRAINT inventory_reservations_shop_id_order_item_id_variant_id_fkey FOREIGN KEY (shop_id, order_item_id, variant_id) REFERENCES order_items(shop_id, id, variant_id);

ALTER TABLE media_uploads
    ADD CONSTRAINT media_uploads_shop_id_media_object_id_fkey FOREIGN KEY (shop_id, media_object_id) REFERENCES media_objects(shop_id, id);

ALTER TABLE media_uploads
    ADD CONSTRAINT media_uploads_shop_id_product_id_fkey FOREIGN KEY (shop_id, product_id) REFERENCES products(shop_id, id);

ALTER TABLE option_values
    ADD CONSTRAINT option_values_shop_id_product_id_option_id_fkey FOREIGN KEY (shop_id, product_id, option_id) REFERENCES product_options(shop_id, product_id, id);

ALTER TABLE order_items
    ADD CONSTRAINT order_items_shop_id_order_id_fkey FOREIGN KEY (shop_id, order_id) REFERENCES orders(shop_id, id);

ALTER TABLE order_items
    ADD CONSTRAINT order_items_shop_id_product_id_variant_id_fkey FOREIGN KEY (shop_id, product_id, variant_id) REFERENCES product_variants(shop_id, product_id, id);

ALTER TABLE order_support_workflows
    ADD CONSTRAINT order_support_workflows_order_id_fkey FOREIGN KEY (order_id) REFERENCES orders(id);

ALTER TABLE order_support_workflows
    ADD CONSTRAINT order_support_workflows_shop_id_order_id_refund_request_id_fkey FOREIGN KEY (shop_id, order_id, refund_request_id) REFERENCES refund_requests(shop_id, order_id, id);

ALTER TABLE orders
    ADD CONSTRAINT orders_shop_id_quote_id_fkey FOREIGN KEY (shop_id, quote_id) REFERENCES checkout_quotes(shop_id, id);

ALTER TABLE payment_attempts
    ADD CONSTRAINT payment_attempts_shop_id_order_id_fkey FOREIGN KEY (shop_id, order_id) REFERENCES orders(shop_id, id);

ALTER TABLE product_images
    ADD CONSTRAINT product_images_shop_id_media_object_id_fkey FOREIGN KEY (shop_id, media_object_id) REFERENCES media_objects(shop_id, id);

ALTER TABLE product_images
    ADD CONSTRAINT product_images_shop_id_product_id_fkey FOREIGN KEY (shop_id, product_id) REFERENCES products(shop_id, id);

ALTER TABLE product_options
    ADD CONSTRAINT product_options_shop_id_product_id_fkey FOREIGN KEY (shop_id, product_id) REFERENCES products(shop_id, id);

ALTER TABLE product_simple_conversions
    ADD CONSTRAINT product_simple_conversions_shop_id_product_id_default_vari_fkey FOREIGN KEY (shop_id, product_id, default_variant_id) REFERENCES product_variants(shop_id, product_id, id);

ALTER TABLE product_simple_conversions
    ADD CONSTRAINT product_simple_conversions_shop_id_product_id_fkey FOREIGN KEY (shop_id, product_id) REFERENCES products(shop_id, id);

ALTER TABLE product_variants
    ADD CONSTRAINT product_variants_shop_id_product_id_fkey FOREIGN KEY (shop_id, product_id) REFERENCES products(shop_id, id);

ALTER TABLE refund_outcomes
    ADD CONSTRAINT refund_outcomes_order_id_fkey FOREIGN KEY (order_id) REFERENCES orders(id);

ALTER TABLE refund_outcomes
    ADD CONSTRAINT refund_outcomes_payment_attempt_id_fkey FOREIGN KEY (payment_attempt_id) REFERENCES payment_attempts(id);

ALTER TABLE refund_outcomes
    ADD CONSTRAINT refund_outcomes_shop_id_order_id_payment_attempt_id_fkey FOREIGN KEY (shop_id, order_id, payment_attempt_id) REFERENCES payment_attempts(shop_id, order_id, id);

ALTER TABLE refund_outcomes
    ADD CONSTRAINT refund_outcomes_shop_id_order_id_refund_request_id_fkey FOREIGN KEY (shop_id, order_id, refund_request_id) REFERENCES refund_requests(shop_id, order_id, id);

ALTER TABLE refund_outcomes
    ADD CONSTRAINT refund_outcomes_shop_id_order_id_refund_request_id_payment_fkey FOREIGN KEY (shop_id, order_id, refund_request_id, payment_attempt_id) REFERENCES refund_requests(shop_id, order_id, id, payment_attempt_id);

ALTER TABLE refund_requests
    ADD CONSTRAINT refund_requests_order_id_buyer_user_id_fkey FOREIGN KEY (order_id, buyer_user_id) REFERENCES orders(id, buyer_user_id);

ALTER TABLE refund_requests
    ADD CONSTRAINT refund_requests_order_id_fkey FOREIGN KEY (order_id) REFERENCES orders(id);

ALTER TABLE refund_requests
    ADD CONSTRAINT refund_requests_payment_attempt_id_fkey FOREIGN KEY (payment_attempt_id) REFERENCES payment_attempts(id);

ALTER TABLE refund_requests
    ADD CONSTRAINT refund_requests_payment_attempt_id_fkey1 FOREIGN KEY (payment_attempt_id) REFERENCES verified_charges(attempt_id);

ALTER TABLE refund_requests
    ADD CONSTRAINT refund_requests_shop_id_order_id_payment_attempt_id_fkey FOREIGN KEY (shop_id, order_id, payment_attempt_id) REFERENCES payment_attempts(shop_id, order_id, id);

ALTER TABLE refund_stock_adjustments
    ADD CONSTRAINT refund_stock_adjustments_order_id_fkey FOREIGN KEY (order_id) REFERENCES orders(id);

ALTER TABLE refund_stock_adjustments
    ADD CONSTRAINT refund_stock_adjustments_order_item_id_fkey FOREIGN KEY (order_item_id) REFERENCES order_items(id);

ALTER TABLE refund_stock_adjustments
    ADD CONSTRAINT refund_stock_adjustments_outcome_id_fkey FOREIGN KEY (outcome_id) REFERENCES refund_outcomes(id);

ALTER TABLE refund_stock_adjustments
    ADD CONSTRAINT refund_stock_adjustments_shop_id_order_id_order_item_id_fkey FOREIGN KEY (shop_id, order_id, order_item_id) REFERENCES order_items(shop_id, order_id, id);

ALTER TABLE refund_stock_adjustments
    ADD CONSTRAINT refund_stock_adjustments_shop_id_order_id_outcome_id_fkey FOREIGN KEY (shop_id, order_id, outcome_id) REFERENCES refund_outcomes(shop_id, order_id, id);

ALTER TABLE refund_stock_adjustments
    ADD CONSTRAINT refund_stock_adjustments_shop_id_order_item_id_variant_id_fkey FOREIGN KEY (shop_id, order_item_id, variant_id) REFERENCES order_items(shop_id, id, variant_id);

ALTER TABLE refund_stock_adjustments
    ADD CONSTRAINT refund_stock_adjustments_variant_id_fkey FOREIGN KEY (variant_id) REFERENCES product_variants(id);

ALTER TABLE stock_alert_events
    ADD CONSTRAINT stock_alert_events_shop_id_variant_id_fkey FOREIGN KEY (shop_id, variant_id) REFERENCES stock_alert_rules(shop_id, variant_id);

ALTER TABLE stock_alert_rules
    ADD CONSTRAINT stock_alert_rules_shop_id_variant_id_fkey FOREIGN KEY (shop_id, variant_id) REFERENCES product_variants(shop_id, id);

ALTER TABLE variant_option_values
    ADD CONSTRAINT variant_option_values_shop_id_product_id_option_id_value_i_fkey FOREIGN KEY (shop_id, product_id, option_id, value_id) REFERENCES option_values(shop_id, product_id, option_id, id);

ALTER TABLE variant_option_values
    ADD CONSTRAINT variant_option_values_shop_id_product_id_variant_id_fkey FOREIGN KEY (shop_id, product_id, variant_id) REFERENCES product_variants(shop_id, product_id, id);

ALTER TABLE verified_charges
    ADD CONSTRAINT verified_charges_attempt_id_provider_provider_reference_fkey FOREIGN KEY (attempt_id, provider, provider_reference) REFERENCES payment_attempts(id, provider, provider_reference);

ALTER TABLE verified_charges
    ADD CONSTRAINT verified_charges_shop_id_order_id_attempt_id_fkey FOREIGN KEY (shop_id, order_id, attempt_id) REFERENCES payment_attempts(shop_id, order_id, id);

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

-- Financial reads include only final returns. Hosts can project additional
-- settlement ledgers into this shape without exposing reservations.
CREATE VIEW settled_refunds AS
SELECT id,shop_id,order_id,payment_attempt_id,amount_irr,created_at FROM refund_outcomes;

-- A credential outage pauses only this operation. Recovery requires review.
CREATE TABLE payment_operation_reviews (
 shop_id uuid NOT NULL,
 attempt_id uuid NOT NULL,
 operation text NOT NULL CHECK (operation IN ('cancel','bale') OR operation LIKE 'refund:_%'),
 reason text NOT NULL DEFAULT 'original_credentials_unavailable',
 evidence text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 reviewed_at timestamptz,
 PRIMARY KEY (shop_id,attempt_id,operation),
 FOREIGN KEY (shop_id,attempt_id) REFERENCES payment_attempts(shop_id,id)
);
