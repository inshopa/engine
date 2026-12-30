package database

import (
	"context"
	"inshopa.ir/engine/commercepg/migrations"
	"inshopa.ir/engine/commercepg/migrations/contracttest"
	"os"
	"testing"
)

// Run against an empty, disposable database. Each case rolls back its entire fixture.
func TestCommerceUpgrade(t *testing.T) {
	dsn := os.Getenv("ENGINE_MIGRATION_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires separate blank inshopa_engine_test")
	}
	db, e := Open(dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	ctx := context.Background()
	var ok bool
	if e = db.QueryRow("SELECT current_database()='inshopa_engine_test' AND to_regnamespace('engine') IS NULL").Scan(&ok); e != nil || !ok {
		t.Fatal("requires blank inshopa_engine_test", e)
	}
	for _, mode := range []string{"clean", "legacy", "partial", "bad-data"} {
		t.Run(mode, func(t *testing.T) {
			tx, e := db.BeginTx(ctx, nil)
			if e != nil {
				t.Fatal(e)
			}
			defer tx.Rollback()
			exec := func(q string) {
				t.Helper()
				if _, e := tx.Exec(q); e != nil {
					t.Fatal(e)
				}
			}
			if mode != "clean" {
				raw, _ := files.ReadFile("migrations/001_initial.sql")
				exec(string(raw))
				exec(`INSERT INTO shops(id,name) VALUES('a','one'),('b','two');
 INSERT INTO products(shop,id,title) SELECT id,'shared','Book' FROM shops;
 INSERT INTO variants(shop,id,product,title,price,stock) SELECT id,'same','shared','One',300,10 FROM shops;`)
				if mode == "partial" {
					exec("ALTER TABLE variants ALTER COLUMN reserved DROP NOT NULL")
				}
				if mode == "bad-data" {
					exec("UPDATE products SET media='[\"foreign\"]' WHERE shop='a'")
				}
			}
			exec("SAVEPOINT old")
			e = runTx(ctx, tx, "apply")
			if mode == "partial" || mode == "bad-data" {
				if e == nil {
					t.Fatal("unsafe adoption")
				}
				exec("ROLLBACK TO old")
				if mode == "partial" {
					exec("ALTER TABLE variants ALTER COLUMN reserved SET NOT NULL")
				} else {
					exec("UPDATE products SET media='[]'")
				}
				e = runTx(ctx, tx, "apply")
			}
			if e != nil {
				t.Fatal(e)
			}
			if e = runTx(ctx, tx, "status"); e != nil {
				t.Fatal(e)
			}
			if e = runTx(ctx, tx, "apply"); e != nil {
				t.Fatal(e)
			}
			var shops, variants int
			if e = tx.QueryRow("SELECT (SELECT count(*) FROM shops),(SELECT count(distinct id) FROM product_variants)").Scan(&shops, &variants); e != nil {
				t.Fatal(e)
			}
			if mode == "clean" && (shops != 1 || variants != 0) || mode != "clean" && (shops != 2 || variants != 2) {
				t.Fatal(shops, variants)
			}
			// Restore a dashboard-only 003 installation and keep its active link unprivileged.
			exec("ALTER TABLE sessions DROP COLUMN storefront_link, DROP COLUMN storefront_host; ALTER TABLE dashboard_links DROP COLUMN storefront; DELETE FROM host_revisions WHERE version=4")
			exec("INSERT INTO dashboard_links(id,shop,platform,revision,base,issuer_key,state,expires_at) SELECT 'previous',id,'platform',1,'https://engine.example','fixture','active',now() FROM shops LIMIT 1")
			if runTx(ctx, tx, "status") == nil {
				t.Fatal("missing host 004 accepted")
			}
			if err := runTx(ctx, tx, "apply"); err != nil {
				t.Fatal(err)
			}
			var dashboardOnly bool
			if err := tx.QueryRow("SELECT state='active' AND NOT storefront FROM dashboard_links WHERE id='previous'").Scan(&dashboardOnly); err != nil || !dashboardOnly {
				t.Fatal("link scope changed during upgrade", err)
			}
			// Recreate the released 002 boundary inside this disposable transaction.
			exec("ALTER TABLE sessions DROP COLUMN storefront_link, DROP COLUMN storefront_host; DROP TABLE dashboard_uploads,dashboard_requests,dashboard_links,dashboard_instance; ALTER TABLE audit_log DROP COLUMN dashboard_actor; DELETE FROM host_revisions WHERE version>=3")
			if runTx(ctx, tx, "status") == nil {
				t.Fatal("missing host 003 accepted")
			}
			if e = runTx(ctx, tx, "apply"); e != nil {
				t.Fatal(e)
			}
			exec("SAVEPOINT valid_host")
			exec("UPDATE host_revisions SET digest='changed' WHERE version>=3")
			if runTx(ctx, tx, "apply") == nil {
				t.Fatal("modified host history accepted")
			}
			exec("ROLLBACK TO valid_host")
			exec("SAVEPOINT next_revision")
			history := append(migrations.All(), contracttest.Next())
			if runHistory(ctx, tx, "status", history) == nil {
				t.Fatal("missing future migration accepted")
			}
			for range 2 {
				if err := runHistory(ctx, tx, "apply", history); err != nil {
					t.Fatal(err)
				}
			}
			exec("SELECT fixture FROM products LIMIT 0")
			if migrations.Current(ctx, tx) == nil {
				t.Fatal("old binary accepted newer history")
			}
			exec("ROLLBACK TO next_revision")
			if err := migrations.Current(ctx, tx); err != nil {
				t.Fatal(err)
			}
			exec("UPDATE commerce_revisions SET digest='changed'")
			if e = migrations.Current(ctx, tx); e == nil {
				t.Fatal("accepted changed history")
			}
		})
	}
}
