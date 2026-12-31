package contracttest

import (
	"database/sql"
	"testing"
)

// Readiness exercises a populated cart in a disposable shop. Each host reads
// its real panel and storefront and attempts to create a quote.
func Readiness(t *testing.T, db *sql.DB, shop string, toggle func(bool), check func(*testing.T, bool, int) string) {
	t.Helper()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, append([]any{shop}, args...)...); err != nil {
			t.Fatal(err)
		}
	}
	var province, city, coverage string
	var local, other int64
	if err := db.QueryRow("SELECT origin_province,origin_city,coverage,local_fee_irr,other_fee_irr FROM shipping_settings WHERE shop_id=$1", shop).Scan(&province, &city, &coverage, &local, &other); err != nil {
		t.Fatal(err)
	}
	run := func(name, code string) {
		t.Run(name, func(t *testing.T) {
			want := 409
			if code == "" {
				want = 201
			}
			if got := check(t, code == "", want); got != code {
				t.Fatalf("quote error %q, want %q", got, code)
			}
		})
	}
	exec("UPDATE products SET status='draft' WHERE shop_id=$1")
	run("no published product", "STOCK_UNAVAILABLE")
	exec("UPDATE products SET status='published',variant_mode='choices' WHERE shop_id=$1")
	run("invalid variant shape", "STOCK_UNAVAILABLE")
	exec("UPDATE products SET variant_mode='simple' WHERE shop_id=$1")
	exec("UPDATE product_variants SET status='archived' WHERE shop_id=$1")
	run("inactive variant", "STOCK_UNAVAILABLE")
	exec("UPDATE product_variants SET status='active' WHERE shop_id=$1")
	exec("UPDATE shipping_settings SET origin_city='not-a-city' WHERE shop_id=$1")
	run("invalid origin", "SHIPPING_NOT_READY")
	exec("DELETE FROM shipping_settings WHERE shop_id=$1")
	run("missing shipping", "SHIPPING_NOT_READY")
	exec("INSERT INTO shipping_settings(shop_id,origin_province,origin_city,coverage,local_fee_irr,other_fee_irr) VALUES ($1,$2,$3,$4,$5,$6)", province, city, coverage, local, other)
	toggle(false)
	run("no payment method", "GATEWAY_NOT_READY")
	toggle(true)
	run("ready", "")
}
