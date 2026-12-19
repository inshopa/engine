package orders

import (
	"context"
	"encoding/json"
	"time"
)

// The reader must apply buyer and shop predicates together before pagination.
// No unscoped lookup, even for an authenticated host.
func List(ctx context.Context, r Reader, s Scope, limit, offset int) ([]Summary, error) {
	if s.Buyer == "" && s.Shop == "" {
		return nil, ErrAccess
	}
	rows, err := r.List(ctx, s, limit, offset)
	if err != nil {
		return nil, err
	}
	for _, v := range rows {
		if s.Shop != "" && s.Shop != v.ShopID {
			return nil, ErrAccess
		}
	}
	return rows, nil
}

func Pending(status string, deadline, now time.Time) bool {
	return status == "pending" && now.Before(deadline)
}

func Get(ctx context.Context, r Reader, s Scope, id string, now func() time.Time) (Details, error) {
	if id == "" || s.Buyer == "" && s.Shop == "" {
		return Details{}, ErrAccess
	}
	v, err := r.Order(ctx, s, id)
	if err != nil {
		return Details{}, err
	}
	if v.ID != id || s.Shop != "" && s.Shop != v.ShopID {
		return Details{}, ErrAccess
	}
	if !s.Delivery {
		v.Buyer = json.RawMessage("{}")
		v.Snapshot = json.RawMessage("{}")
	}
	if v.Attempts, err = r.Attempts(ctx, id); err != nil {
		return Details{}, err
	}
	if v.Charges, err = r.Charges(ctx, id); err != nil {
		return Details{}, err
	}
	if v.Items, err = r.Items(ctx, id); err != nil {
		return Details{}, err
	}
	failed := len(v.Attempts) > 0
	v.Checking, v.Retry = false, false
	for _, a := range v.Attempts {
		failed = failed && a.Status == "failed"
		switch a.Status {
		case "unknown", "initiating", "pending":
			v.Checking = true
		}
	}
	// A failed advisory read must never hide an existing order.
	if failed && s.Buyer != "" && Pending(v.Status, v.Expires, now()) {
		held, e := r.Held(ctx, id)
		v.Retry = e == nil && held
	}
	return v, nil
}
