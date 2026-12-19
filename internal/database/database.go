// Package database owns only the standalone Engine schema.
package database

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	_ "github.com/lib/pq"
)

//go:embed migrations/001_initial.sql
var initial string

func Migrate(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(1946852121)"); err != nil {
		return err
	}
	var installed bool
	if err = tx.QueryRowContext(ctx, "SELECT to_regclass('engine.shops') IS NOT NULL").Scan(&installed); err != nil {
		return err
	}
	if !installed {
		if _, err = tx.ExecContext(ctx, initial); err != nil {
			return fmt.Errorf("apply 001: %w", err)
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO engine.shops(id,name,settings) VALUES (gen_random_uuid()::text,'Default',jsonb_build_object('initial',true))"); err != nil {
			return err
		}
	}
	return tx.Commit()
}
