-- Keep opaque buyer IDs and existing sessions. Only commerce keys change.
CREATE FUNCTION pg_temp.import_id(s text,k text,v text) RETURNS uuid LANGUAGE SQL STABLE AS $$
 SELECT mapped FROM engine.imported_ids WHERE (shop,entity,original)=(s,k,v)
$$;
DO $$
DECLARE bad record;
BEGIN
 SELECT shop,id INTO bad FROM engine_previous.products WHERE media<>'[]'::jsonb LIMIT 1;
 IF FOUND THEN RAISE EXCEPTION 'shop %, product % needs object metadata before migration',bad.shop,bad.id; END IF;
 SELECT shop,product INTO bad FROM engine_previous.variants GROUP BY shop,product HAVING count(*)>1 LIMIT 1;
 IF FOUND THEN RAISE EXCEPTION 'shop %, product % lacks option definitions',bad.shop,bad.product; END IF;
 SELECT shop,id INTO bad FROM engine_previous.orders WHERE jsonb_typeof(snapshot->'items') IS DISTINCT FROM 'array' OR snapshot->>'phone' IS NULL OR snapshot->>'shipping_irr' IS NULL LIMIT 1;
 IF FOUND THEN RAISE EXCEPTION 'shop %, order % lacks items, phone or shipping',bad.shop,bad.id; END IF;
END $$;
INSERT INTO products(id,shop_id,title,status)
 SELECT pg_temp.import_id(shop,'products',id),shop_uuid(shop),title,CASE WHEN published THEN 'published' ELSE 'draft' END FROM engine_previous.products;
INSERT INTO product_variants(id,shop_id,product_id,sku,combination_key,price_irr,stock_available)
 SELECT pg_temp.import_id(shop,'variants',id),shop_uuid(shop),pg_temp.import_id(shop,'products',product),null,'default',price,stock-reserved FROM engine_previous.variants;
INSERT INTO carts(id,user_id,shop_id) SELECT gen_random_uuid(),b.commerce_id,b.shop_id FROM engine_previous.carts c JOIN buyers b ON b.shop=c.shop AND b.id=c.buyer;
INSERT INTO cart_items SELECT c.shop_id,c.id,(SELECT product_id FROM product_variants WHERE id=pg_temp.import_id(b.shop,'variants',i.key)),pg_temp.import_id(b.shop,'variants',i.key),i.value::bigint
 FROM engine_previous.carts a JOIN buyers b ON b.shop=a.shop AND b.id=a.buyer JOIN carts c ON c.user_id=b.commerce_id CROSS JOIN LATERAL jsonb_each_text(a.items) i;
-- Force a new quote after a legacy cart changes identity.
INSERT INTO checkout_quotes(id,user_id,shop_id,fingerprint,snapshot,expires_at)
 SELECT pg_temp.import_id(q.shop,'quotes',q.id),b.commerce_id,b.shop_id,'legacy',q.snapshot,q.expires FROM engine_previous.quotes q JOIN buyers b ON b.shop=q.shop AND b.id=q.buyer;
INSERT INTO orders(id,shop_id,buyer_user_id,checkout_idempotency_key,request_hash,quote_id,buyer_snapshot,quote_snapshot,status,total_irr,shipping_irr,expires_at)
 SELECT pg_temp.import_id(o.shop,'orders',o.id),b.shop_id,b.commerce_id,o.request_key,
 encode(sha256(convert_to(pg_temp.import_id(o.shop,'quotes',o.quote)::text||'|'||(SELECT provider FROM engine_previous.attempts WHERE shop=o.shop AND order_id=o.id),'UTF8')),'hex'),
 pg_temp.import_id(o.shop,'quotes',o.quote),jsonb_build_object('user_id',b.commerce_id,'phone',snapshot->'phone','destination',snapshot->'destination'),
 snapshot,o.status,amount,(snapshot->>'shipping_irr')::bigint,expires FROM engine_previous.orders o JOIN buyers b ON b.shop=o.shop AND b.id=o.buyer;
INSERT INTO order_items(id,shop_id,order_id,product_id,variant_id,quantity,unit_price_irr,title,sku,options)
 SELECT gen_random_uuid(),shop_id,id,pg_temp.import_id((SELECT id FROM shops s WHERE s.commerce_id=orders.shop_id),'products',i->>'product_id'),pg_temp.import_id((SELECT id FROM shops s WHERE s.commerce_id=orders.shop_id),'variants',i->>'variant_id'),
 (i->>'quantity')::bigint,(i->>'unit_price_irr')::bigint,i->>'title',coalesce(i->>'sku',''),coalesce(i->'options','{}') FROM orders CROSS JOIN LATERAL jsonb_array_elements(quote_snapshot->'items') i;
INSERT INTO inventory_reservations
 SELECT gen_random_uuid(),o.shop_id,i.id,i.variant_id,i.quantity,o.expires_at,CASE o.status WHEN 'paid' THEN 'consumed' WHEN 'pending' THEN 'held' ELSE 'released' END FROM orders o JOIN order_items i ON i.order_id=o.id;
INSERT INTO gateway_settings(shop_id,provider) SELECT DISTINCT shop_uuid(shop),provider FROM engine_previous.attempts;
INSERT INTO payment_attempts(id,shop_id,order_id,gateway_version_id,original_host,expected_amount_irr,idempotency_key,status,provider_reference,provider,details,bank_order_id)
 SELECT pg_temp.import_id(a.shop,'attempts',a.id),o.shop_id,o.id,g.id,'',o.total_irr,'initial:'||o.checkout_idempotency_key,CASE a.status WHEN 'new' THEN 'initiating' ELSE a.status END,a.reference,a.provider,a.details,
 CASE WHEN a.provider IN ('parsian','sadad','pasargad','saman','behpardakht','irankish') THEN nextval('payment_attempt_bank_order_id_seq') END
 FROM engine_previous.attempts a JOIN orders o ON o.id=pg_temp.import_id(a.shop,'orders',a.order_id) JOIN gateway_settings g ON g.shop_id=o.shop_id AND g.provider=a.provider;
INSERT INTO verified_charges(id,shop_id,order_id,attempt_id,provider_reference,amount_irr,disposition,provider)
 SELECT pg_temp.import_id(c.shop,'charges',c.id),a.shop_id,a.order_id,a.id,a.provider_reference,c.amount,c.disposition,a.provider FROM engine_previous.charges c JOIN payment_attempts a ON a.id=pg_temp.import_id(c.shop,'attempts',c.attempt);
UPDATE orders o SET accepted_payment_attempt_id=c.attempt_id FROM verified_charges c WHERE c.order_id=o.id AND c.disposition='accepted';
INSERT INTO refunds(shop,id,charge,amount,status) SELECT shop,id,pg_temp.import_id(shop,'charges',charge),amount,status FROM engine_previous.refunds;
UPDATE jobs j SET id=kind||'-'||m.mapped::text,payload=jsonb_set(payload,'{key}',to_jsonb(m.mapped::text))
 FROM imported_ids m WHERE j.shop=m.shop AND m.original=j.payload->>'key' AND m.entity=CASE j.kind WHEN 'payment' THEN 'attempts' WHEN 'cancel' THEN 'attempts' WHEN 'expire' THEN 'orders' END;
DO $$
DECLARE bad record;
BEGIN
 SELECT v.shop,v.id INTO bad FROM engine_previous.variants v WHERE v.reserved<>(SELECT coalesce(sum(quantity),0) FROM inventory_reservations WHERE variant_id=pg_temp.import_id(v.shop,'variants',v.id) AND status='held') LIMIT 1;
 IF FOUND THEN RAISE EXCEPTION 'shop %, variant % reservation mismatch',bad.shop,bad.id; END IF;
 SELECT shop_id,id INTO bad FROM orders o WHERE total_irr IS DISTINCT FROM shipping_irr+(SELECT sum(quantity*unit_price_irr) FROM order_items WHERE order_id=o.id) OR (status='paid' AND accepted_payment_attempt_id IS NULL) LIMIT 1;
 IF FOUND THEN RAISE EXCEPTION 'shop %, order % settlement mismatch',bad.shop_id,bad.id; END IF;
END $$;

-- A successful INSERT is insufficient when a join can discard a source row.
DO $verify$
DECLARE
 s record;
 kind text;
 expected bigint;
 copied bigint;
BEGIN
 FOR s IN SELECT id,commerce_id FROM shops LOOP
  FOREACH kind IN ARRAY ARRAY['products','variants','quotes','orders','attempts','charges','carts','refunds'] LOOP
   EXECUTE format('SELECT count(*) FROM engine_previous.%I WHERE shop=$1',kind) INTO expected USING s.id;
   EXECUTE format('SELECT count(*) FROM engine.%I WHERE shop_id=$1',CASE kind
    WHEN 'variants' THEN 'product_variants' WHEN 'quotes' THEN 'checkout_quotes'
    WHEN 'attempts' THEN 'payment_attempts' WHEN 'charges' THEN 'verified_charges'
    ELSE kind END) INTO copied USING s.commerce_id;
   IF copied<>expected THEN RAISE EXCEPTION 'shop %, % copied % expected %',s.id,kind,copied,expected; END IF;
  END LOOP;
  IF EXISTS(SELECT 1 FROM engine_previous.variants v JOIN product_variants d ON d.id=pg_temp.import_id(v.shop,'variants',v.id)
    WHERE v.shop=s.id AND (d.price_irr<>v.price OR d.stock_available+v.reserved<>v.stock))
    OR (SELECT coalesce(sum(amount),0) FROM engine_previous.charges WHERE shop=s.id)<>(SELECT coalesce(sum(amount_irr),0) FROM verified_charges WHERE shop_id=s.commerce_id)
    OR (SELECT coalesce(sum(amount),0) FROM engine_previous.refunds WHERE shop=s.id)<>(SELECT coalesce(sum(amount),0) FROM refunds WHERE shop=s.id)
    OR (SELECT count(*) FROM engine_previous.attempts WHERE shop=s.id AND status IN ('new','pending','unknown'))<>(SELECT count(*) FROM payment_attempts WHERE shop_id=s.commerce_id AND status IN ('initiating','pending','unknown'))
    THEN RAISE EXCEPTION 'shop % stock or payment totals changed',s.id; END IF;
  IF EXISTS (SELECT FROM jobs j WHERE j.shop=s.id AND (
    (j.kind IN ('payment','cancel') AND NOT EXISTS(SELECT FROM payment_attempts WHERE shop_id=s.commerce_id AND id::text=j.payload->>'key'))
    OR (j.kind='expire' AND NOT EXISTS(SELECT FROM orders WHERE shop_id=s.commerce_id AND id::text=j.payload->>'key'))
    OR (j.kind='refund' AND NOT EXISTS(SELECT FROM refunds WHERE shop=s.id AND id=j.payload->>'key'))))
   THEN RAISE EXCEPTION 'shop % unresolved queued operation',s.id; END IF;
 END LOOP;
END $verify$;
