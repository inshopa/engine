package commercepg

import (
	"database/sql"
	"errors"

	"inshopa.ir/engine/commercepg/internal/dbquery"
	"inshopa.ir/engine/core/value"
)

// Missing maps absent database rows to the common domain error.
func Missing(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return value.Missing
	}
	return err
}

// Store never owns a transaction. The caller supplies its query handle.
type Store struct{ q *dbquery.Queries }

func New(q dbquery.DBTX) Store { return Store{q: dbquery.New(q)} }
