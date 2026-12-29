package commercepg

import (
	"database/sql"
	"errors"

	"inshopa.ir/engine/commercepg/internal/dbquery"
	"inshopa.ir/engine/core/value"
)

// Store never owns a transaction. The caller supplies its query handle.
func missing(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return value.Missing
	}
	return err
}

type Store struct{ q *dbquery.Queries }

func New(q dbquery.DBTX) Store { return Store{q: dbquery.New(q)} }
