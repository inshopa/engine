// Package migrations owns the shared pre-launch commerce baseline.
package migrations

import (
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"fmt"
)

//go:embed 001_initial.sql
var shared string

var digest = fmt.Sprintf("%x", sha256.Sum256([]byte(shared)))

// Baseline is embedded once in each host's initial transaction.
func Baseline() string {
	return shared + `
CREATE TABLE commerce_revisions (
 version integer PRIMARY KEY,
 name text NOT NULL UNIQUE,
 digest text NOT NULL,
 applied_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO commerce_revisions(version,name,digest) VALUES (1,'001_initial.sql','` + digest + `');
`
}

type Reader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func Current(ctx context.Context, db Reader) error {
	var ok bool
	if err := db.QueryRowContext(ctx, `SELECT count(*)=1 AND bool_and(version=1 AND name='001_initial.sql' AND digest=$1) FROM commerce_revisions`, digest).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("commerce baseline mismatch")
	}
	return nil
}
