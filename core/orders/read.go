package orders

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// Scope is issued by the host after authentication. Buyer without Shop means
// the account's own orders across shops. Staff must always be shop-scoped.
type Scope struct {
	Buyer, Shop string
	Delivery    bool
}

var ErrAccess = errors.New("ORDER_NOT_FOUND")

type Summary struct {
	ID, ShopID, ShopName, Status, Fulfillment string
	Hold                                      bool
	Total                                     int64
	Created, Expires                          time.Time
}
type Details struct {
	Summary
	Shipping        int64
	Tracking        string
	Accepted        *string
	Buyer, Snapshot json.RawMessage
	Items           []Item
	Attempts        []Attempt
	Charges         []Charge
	Checking, Retry bool
}
type Item struct {
	ID, ProductID, VariantID, Title, SKU string
	Quantity, UnitPrice, Restocked       int64
	Options                              json.RawMessage
}
type Attempt struct {
	ID, Status, Provider, Mode string
	Verified                   *time.Time
	Amount                     int64
}
type Charge struct {
	ID, AttemptID, Provider, Mode, Disposition string
	Amount                                     int64
}
type Reader interface {
	List(context.Context, Scope, int, int) ([]Summary, error)
	Order(context.Context, Scope, string) (Details, error)
	Attempts(context.Context, string) ([]Attempt, error)
	Charges(context.Context, string) ([]Charge, error)
	Items(context.Context, string) ([]Item, error)
	Held(context.Context, string) (bool, error)
}
