package payments

// Evidence is supplied by a trusted verification adapter, never a browser.
type Evidence struct {
	ShopID, OrderID               string
	AttemptID, Outcome, Reference string
	Amount                        int64
}
