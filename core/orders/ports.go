package orders

import (
	"context"
	"encoding/json"
	"time"

	"inshopa.ir/engine/core/catalog"
	"inshopa.ir/engine/core/value"
)

type CartReader interface {
	GetCart(ctx context.Context, in GetCartInput) (GetCartRecord, error)
	ListCartItems(ctx context.Context, in ListCartItemsInput) ([]ListCartItemsRecord, error)
	ListCarts(ctx context.Context, in ListCartsInput) ([]ListCartsRecord, error)
	Values(context.Context, string, string) (map[string][]catalog.VariantOptionValue, error)
}
type CartWriter interface {
	AdvanceCart(ctx context.Context, in AdvanceCartInput) error
	ClearCart(ctx context.Context, in ClearCartInput) error
	CreateCart(ctx context.Context, in CreateCartInput) error
	GetPurchasableVariantProduct(ctx context.Context, in GetPurchasableVariantProductInput) (string, error)
	LockCart(ctx context.Context, in LockCartInput) (string, error)
	RemoveCartItem(ctx context.Context, in RemoveCartItemInput) error
	SetCartItem(ctx context.Context, in SetCartItemInput) error
	NewID() string
	Open(context.Context, string) error
}
type Pricing interface {
	GetCart(ctx context.Context, in GetCartInput) (GetCartRecord, error)
	ListQuoteItems(ctx context.Context, in ListQuoteItemsInput) ([]ListQuoteItemsRecord, error)
	ReadShipping(ctx context.Context, in ReadShippingInput) (ReadShippingRecord, error)
	Open(context.Context, string) error
	Phone(context.Context, string) (string, error)
	City(string, string) bool
	Labels(context.Context, string, string, string) (map[string]string, error)
}
type QuoteWriter interface {
	HasPaymentMethod(context.Context, string) (bool, error)
	Now() time.Time
	SaveQuote(ctx context.Context, in SaveQuoteInput) error
	NewID() string
}
type Checkout interface {
	CreateOrder(ctx context.Context, in CreateOrderInput) error
	CreateOrderItem(ctx context.Context, in CreateOrderItemInput) error
	CreateReservation(ctx context.Context, in CreateReservationInput) error
	GetCheckoutQuote(ctx context.Context, in GetCheckoutQuoteInput) (GetCheckoutQuoteRecord, error)
	GetFirstAttempt(ctx context.Context, in GetFirstAttemptInput) (string, error)
	GetIdempotentOrder(ctx context.Context, in GetIdempotentOrderInput) (GetIdempotentOrderRecord, error)
	CartWriter
	Pricing
	QuoteWriter
	Enabled(context.Context, string) error
	PaymentGateway
	ExpireAt(context.Context, string, time.Time) error
	Capture(context.Context, string, string) error
	Reserve(context.Context, string, string, int64) (int64, error)
}

// PaymentGateway validates the chosen method against the authoritative amount
// for both new orders and retries before a payment job can be created.
type PaymentGateway interface {
	Gateway(context.Context, string, string, int64) (string, error)
	Attempt(context.Context, string, string, string, int64, string) (string, error)
}
type Retry interface {
	Now() time.Time
	LockBuyerOrderForRetry(ctx context.Context, in LockBuyerOrderForRetryInput) (LockBuyerOrderForRetryRecord, error)
	ReservationsHeld(ctx context.Context, in ReservationsHeldInput) (bool, error)
	FindRetryAttempt(ctx context.Context, in FindRetryAttemptInput) (FindRetryAttemptRecord, error)
	HasUnfailedAttempt(ctx context.Context, in HasUnfailedAttemptInput) (bool, error)
	LastAttemptProvider(ctx context.Context, in LastAttemptProviderInput) (string, error)
	PaymentGateway
}
type Cancellation interface {
	CancelOrder(ctx context.Context, in CancelOrderInput) error
	LockBuyerOrderForCancel(ctx context.Context, in LockBuyerOrderForCancelInput) (LockBuyerOrderForCancelRecord, error)
	Release(context.Context, string) error
}
type Fulfillment interface {
	IsFullyRefunded(ctx context.Context, in IsFullyRefundedInput) (bool, error)
	LockFulfillmentOrder(ctx context.Context, in LockFulfillmentOrderInput) (LockFulfillmentOrderRecord, error)
	SetFulfillment(ctx context.Context, in SetFulfillmentInput) error
	Audit(context.Context, string, string, any) error
	CheckTracking(context.Context, string, string, string, bool) error
	Delivered(context.Context, string, string, string) error
}
type AdvanceCartInput struct {
	CartID string
}

type CancelOrderInput struct {
	OrderID string
}

type ClearCartInput struct {
	CartID string
}

type CreateCartInput struct {
	CartID string
	UserID string
	ShopID string
}

type CreateOrderInput struct {
	OrderID        string
	ShopID         string
	UserID         string
	IdempotencyKey string
	RequestHash    string
	QuoteID        string
	BuyerSnapshot  json.RawMessage
	QuoteSnapshot  json.RawMessage
	TotalIrr       int64
	ShippingIrr    int64
	CreatedAt      time.Time
	ExpiresAt      time.Time
}

type CreateOrderItemInput struct {
	ItemID       string
	ShopID       string
	OrderID      string
	ProductID    string
	VariantID    string
	Quantity     int64
	UnitPriceIrr int64
	Title        string
	Sku          string
	Options      json.RawMessage
}

type CreateReservationInput struct {
	ReservationID string
	ShopID        string
	ItemID        string
	VariantID     string
	Quantity      int64
	ExpiresAt     time.Time
}

type GetCartInput struct {
	UserID string
	ShopID string
}

type GetCartRecord struct {
	ID       string
	Revision int64
}

type GetCheckoutQuoteInput struct {
	QuoteID string
	UserID  string
	ShopID  string
}

type GetCheckoutQuoteRecord struct {
	Snapshot    json.RawMessage
	Fingerprint string
	ExpiresAt   time.Time
}

type GetFirstAttemptInput struct {
	OrderID string
}

type GetIdempotentOrderInput struct {
	UserID         string
	ShopID         string
	IdempotencyKey string
}

type GetIdempotentOrderRecord struct {
	ID          string
	RequestHash string
}

type GetPurchasableVariantProductInput struct {
	VariantID string
	ShopID    string
}

type IsFullyRefundedInput struct {
	AttemptID string
}

type ListCartItemsInput struct {
	CartID string
}

type ListCartItemsRecord struct {
	VariantID      string
	ProductID      string
	Quantity       int64
	PriceIrr       int64
	StockAvailable int64
	Title          string
	VariantStatus  string
	ProductStatus  string
}

type ListCartsInput struct {
	UserID     string
	ShopID     string
	PageOffset int64
	PageLimit  int32
}

type ListCartsRecord struct {
	ID        string
	ShopID    string
	Revision  int64
	UpdatedAt time.Time
}

type ListQuoteItemsInput struct {
	CartID string
}

type ListQuoteItemsRecord struct {
	ProductID      string
	VariantID      string
	Quantity       int64
	PriceIrr       int64
	StockAvailable int64
	Title          string
	Sku            string
	VariantStatus  string
	ProductStatus  string
}

type LockBuyerOrderForCancelInput struct {
	OrderID string
	UserID  string
}

type LockBuyerOrderForCancelRecord struct {
	ShopID string
	Status string
}

type LockBuyerOrderForRetryInput struct {
	OrderID string
	UserID  string
}

type LockBuyerOrderForRetryRecord struct {
	ShopID    string
	Status    string
	ExpiresAt time.Time
	TotalIrr  int64
}

type LockCartInput struct {
	UserID string
	ShopID string
}

type LockFulfillmentOrderInput struct {
	OrderID string
	ShopID  string
}

type LockFulfillmentOrderRecord struct {
	Status                   string
	FulfillmentStatus        string
	AcceptedPaymentAttemptID value.String
	ShipmentHold             bool
	Tracking                 string
}

type ReadShippingInput struct {
	ShopID string
}

type ReadShippingRecord struct {
	OriginProvince string
	OriginCity     string
	Coverage       string
	LocalFeeIrr    int64
	OtherFeeIrr    int64
}

type RemoveCartItemInput struct {
	CartID    string
	VariantID string
}

type ReservationsHeldInput struct {
	OrderID string
}

type SaveQuoteInput struct {
	QuoteID     string
	UserID      string
	ShopID      string
	Fingerprint string
	Snapshot    json.RawMessage
	ExpiresAt   time.Time
}

type SetCartItemInput struct {
	ShopID    string
	CartID    string
	ProductID string
	VariantID string
	Quantity  int64
}

type SetFulfillmentInput struct {
	FulfillmentStatus string
	Tracking          string
	OrderID           string
}

type FindRetryAttemptInput struct {
	OrderID        string
	IdempotencyKey string
}

type FindRetryAttemptRecord struct {
	ID       string
	Provider string
}

type HasUnfailedAttemptInput struct {
	OrderID string
}

type LastAttemptProviderInput struct {
	OrderID string
}
