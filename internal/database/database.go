// Package database manages the private host schema and the embedded commerce history.
package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"fmt"
	"net/url"
	"strings"

	_ "github.com/lib/pq"
	"inshopa.ir/engine/commercepg/migrations"
)

//go:embed migrations/*.sql
var files embed.FS

func Open(dsn string) (*sql.DB, error) {
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		u, err := url.Parse(dsn)
		if err != nil {
			return nil, err
		}
		q := u.Query()
		q.Set("search_path", "engine,pg_catalog")
		u.RawQuery = q.Encode()
		dsn = u.String()
	} else {
		dsn += " search_path=engine,pg_catalog"
	}
	return sql.Open("postgres", dsn)
}

func Migrate(ctx context.Context, db *sql.DB) error { return Run(ctx, db, "apply") }
func Run(ctx context.Context, db *sql.DB, mode string) error {
	if mode != "apply" && mode != "dry-run" && mode != "status" {
		return fmt.Errorf("unsupported migration mode %q", mode)
	}
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if err := runTx(ctx, tx, mode); err != nil {
		return err
	}
	if mode != "apply" {
		return tx.Rollback()
	}
	return tx.Commit()
}

func runTx(ctx context.Context, tx *sql.Tx, mode string) error {
	return runHistory(ctx, tx, mode, migrations.All())
}

func runHistory(ctx context.Context, tx *sql.Tx, mode string, history migrations.History) error {
	var e error
	if _, e = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(1946852121)"); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, "SET LOCAL search_path=engine,pg_catalog"); e != nil {
		return e
	}
	var exists, current bool
	if e = tx.QueryRowContext(ctx, "SELECT to_regnamespace('engine') IS NOT NULL,to_regclass('engine.host_revisions') IS NOT NULL").Scan(&exists, &current); e != nil {
		return e
	}
	initSQL, _ := files.ReadFile("migrations/001_initial.sql")
	host, _ := files.ReadFile("migrations/002_host.sql")
	legacy, _ := files.ReadFile("migrations/legacy.sql")
	digest := fmt.Sprintf("%x", sha256.Sum256(append(append(initSQL, host...), legacy...)))
	if !current {
		if mode == "status" {
			return fmt.Errorf("pending standalone schema upgrade")
		}
		if !exists {
			// Use only the host-owned tables from the immutable, released initializer.
			ddl := string(initSQL)
			ddl = ddl[:strings.Index(ddl, "CREATE TABLE products (")] + ddl[strings.Index(ddl, "CREATE TABLE jobs ("):]
			if _, e = tx.ExecContext(ctx, ddl); e != nil {
				return e
			}
			if _, e = tx.ExecContext(ctx, "INSERT INTO engine.shops(id,name,settings) VALUES(gen_random_uuid()::text,'Default',jsonb_build_object('initial',true))"); e != nil {
				return e
			}
		} else if e = stage(ctx, tx); e != nil {
			return fmt.Errorf("validate legacy Engine: %w", e)
		}
		if _, e = tx.ExecContext(ctx, migrations.Journal+"CREATE TABLE host_revisions(version integer PRIMARY KEY,digest text NOT NULL)"); e != nil {
			return e
		}
	} else {
		var ok bool
		if e = tx.QueryRowContext(ctx, "SELECT count(*) FILTER(WHERE version=2 AND digest=$1)=1 AND bool_and(version IN (2,3,4)) FROM host_revisions", digest).Scan(&ok); e != nil {
			return e
		}
		if !ok {
			return fmt.Errorf("unknown or changed standalone migration history")
		}
	}
	pending, e := history.Pending(ctx, tx)
	if e != nil {
		return e
	}
	for _, r := range pending {
		if mode == "status" {
			return fmt.Errorf("pending %s", r.Name)
		}
		if current && r.ID == 1 {
			return fmt.Errorf("missing commerce history")
		}
		if _, e = tx.ExecContext(ctx, r.SQL+r.Record()); e != nil {
			return fmt.Errorf("%s: %w", r.Name, e)
		}
		if r.ID == 1 {
			if _, e = tx.ExecContext(ctx, string(host)); e != nil {
				return fmt.Errorf("host constraints: %w", e)
			}
			if exists {
				if e = convert(ctx, tx); e != nil {
					return fmt.Errorf("legacy conversion: %w", e)
				}
			}
			if _, e = tx.ExecContext(ctx, "INSERT INTO host_revisions VALUES(2,$1)", digest); e != nil {
				return e
			}
		}
	}
	for version, name := range []string{"003_dashboard", "004_storefront"} {
		if err := applyHost(ctx, tx, mode, version+3, name); err != nil {
			return err
		}
	}
	return nil
}
func applyHost(ctx context.Context, tx *sql.Tx, mode string, version int, name string) error {
	ddl, err := files.ReadFile("migrations/" + name + ".sql")
	if err != nil {
		return err
	}
	var applied string
	hash := fmt.Sprintf("%x", sha256.Sum256(ddl))
	err = tx.QueryRowContext(ctx, "SELECT digest FROM host_revisions WHERE version=$1", version).Scan(&applied)
	if err == sql.ErrNoRows {
		if mode == "status" {
			return fmt.Errorf("pending host %s", name)
		}
		if _, err = tx.ExecContext(ctx, string(ddl)); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO host_revisions VALUES($2,$1)", hash, version)
		return err
	}
	if err != nil {
		return err
	}
	if applied != hash {
		return fmt.Errorf("changed host migration %s", name)
	}
	return nil
}
