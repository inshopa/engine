package database

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"inshopa.ir/engine/commercepg/migrations/contracttest"
)

// Run against an empty, disposable database. Each case rolls back its entire fixture.
func TestBaseline(t *testing.T) {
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
	if Run(ctx, db, "status") == nil {
		t.Fatal("empty database reported current")
	}
	if err := Run(ctx, db, "dry-run"); err != nil {
		t.Fatal(err)
	}
	if Run(ctx, db, "status") == nil {
		t.Fatal("dry run persisted")
	}
	for _, test := range []struct{ name, mutation string }{
		{"fresh", ""},
		{"host drift", "UPDATE host_revisions SET digest='changed'"},
		{"old host", "UPDATE host_revisions SET version=2"},
		{"commerce drift", "UPDATE commerce_revisions SET digest='changed'"},
		{"missing commerce", "DELETE FROM commerce_revisions"},
	} {
		t.Run(test.name, func(t *testing.T) {
			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			if err := runTx(ctx, tx, "apply"); err != nil {
				t.Fatal(err)
			}
			if test.mutation != "" {
				if _, err := tx.ExecContext(ctx, test.mutation); err != nil {
					t.Fatal(err)
				}
			}
			for _, mode := range []string{"status", "apply"} {
				if err := runTx(ctx, tx, mode); (err != nil) != (test.mutation != "") {
					t.Fatalf("%s: %v", mode, err)
				}
			}
			var ok bool
			if err := tx.QueryRowContext(ctx, "SELECT count(*)=1 AND bool_and(name='Default') AND (SELECT count(*)=1 FROM dashboard_instance) FROM shops").Scan(&ok); err != nil || !ok {
				t.Fatal("unexpected seeds", err)
			}
		})
	}
}

func TestOnlyInitialSQL(t *testing.T) {
	contracttest.Baseline(t, baselineSQL())
	for _, dir := range []string{"migrations", "../../commercepg/migrations"} {
		files, err := filepath.Glob(filepath.Join(dir, "*.sql"))
		if err != nil || len(files) != 1 || filepath.Base(files[0]) != "001_initial.sql" {
			t.Fatalf("pre-launch %s must have exactly one initial file: %v (%v)", dir, files, err)
		}
	}
}
