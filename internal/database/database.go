// Package database manages the private host schema and the shared commerce baseline.
package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"fmt"
	"net/url"
	"strings"

	_ "github.com/lib/pq"
	"inshopa.ir/engine/commercepg/migrations"
)

//go:embed migrations/001_initial.sql
var host string

func baselineSQL() string { return "CREATE SCHEMA engine;\n" + migrations.Baseline() + host }

// Include both baseline inputs and the operator-facing config generation.
// Bump the generation when SDK, credentials or Compose need manual changes.
func Compatibility() string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte("storefront-key-v1\x00"+baselineSQL())))
}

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
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(1946852121); SET LOCAL search_path=engine,pg_catalog"); err != nil {
		return err
	}
	var exists bool
	if err := tx.QueryRowContext(ctx, "SELECT to_regnamespace('engine') IS NOT NULL").Scan(&exists); err != nil {
		return err
	}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(host)))
	if !exists {
		if mode == "status" {
			return fmt.Errorf("pending standalone baseline")
		}
		if _, err := tx.ExecContext(ctx, baselineSQL()); err != nil {
			return fmt.Errorf("install standalone baseline: %w", err)
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO host_revisions(version,digest) VALUES(1,$1)", digest); err != nil {
			return err
		}
	}
	var current bool
	if err := tx.QueryRowContext(ctx, "SELECT count(*)=1 AND bool_and(version=1 AND digest=$1) FROM host_revisions", digest).Scan(&current); err != nil {
		return fmt.Errorf("check standalone baseline: %w", err)
	}
	if !current {
		return fmt.Errorf("standalone baseline mismatch: use a fresh database")
	}
	return migrations.Current(ctx, tx)
}
