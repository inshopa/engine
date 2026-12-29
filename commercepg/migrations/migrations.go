// Package migrations owns the append-only, host-independent commerce schema.
package migrations

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"strings"
)

//go:embed *.sql
var files embed.FS

type Revision struct {
	ID                int
	Name, SQL, Digest string
}

type History []Revision

func All() History {
	names, err := fs.Glob(files, "*.sql")
	if err != nil || len(names) == 0 {
		panic("missing commerce migrations")
	}
	revisions := make([]Revision, len(names))
	for i, name := range names {
		data, err := files.ReadFile(name)
		if err != nil || !strings.HasPrefix(name, fmt.Sprintf("%03d_", i+1)) || len(data) == 0 {
			panic("invalid commerce migration " + name)
		}
		revisions[i] = Revision{i + 1, name, string(data), fmt.Sprintf("%x", sha256.Sum256(data))}
	}
	return revisions
}

const Journal = "CREATE TABLE commerce_revisions (version integer PRIMARY KEY, name text NOT NULL UNIQUE, digest text NOT NULL, applied_at timestamptz NOT NULL DEFAULT now());\n"

func (r Revision) Record() string {
	return fmt.Sprintf("INSERT INTO commerce_revisions(version,name,digest) VALUES (%d,'%s','%s');\n", r.ID, strings.ReplaceAll(r.Name, "'", "''"), r.Digest)
}

type Reader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// Pending rejects gaps, modified revisions and databases newer than this binary.
func (next History) Pending(ctx context.Context, db Reader) ([]Revision, error) {
	rows, err := db.QueryContext(ctx, "SELECT version,name,digest FROM commerce_revisions ORDER BY version")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int
		var name, digest string
		if err = rows.Scan(&id, &name, &digest); err != nil {
			return nil, err
		}
		if len(next) == 0 || id != next[0].ID || name != next[0].Name || digest != next[0].Digest {
			return nil, fmt.Errorf("unexpected commerce revision %d (%s)", id, name)
		}
		next = next[1:]
	}
	return next, rows.Err()
}

func Current(ctx context.Context, db Reader) error {
	p, e := All().Pending(ctx, db)
	if e == nil && len(p) > 0 {
		return fmt.Errorf("pending commerce migration %s", p[0].Name)
	}
	return e
}
