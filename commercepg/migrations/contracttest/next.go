// Package contracttest supplies a future revision only to disposable database tests.
package contracttest

import (
	"crypto/sha256"
	"fmt"
	"inshopa.ir/engine/commercepg/migrations"
)

func Next() migrations.Revision {
	id := len(migrations.All()) + 1
	const ddl = "ALTER TABLE products ADD COLUMN fixture integer;"
	return migrations.Revision{ID: id, Name: fmt.Sprintf("%03d_test.sql", id), SQL: ddl, Digest: fmt.Sprintf("%x", sha256.Sum256([]byte(ddl)))}
}
