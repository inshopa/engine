// Package media owns the product image lifecycle inside a host transaction.
// The caller locks the product or shop, and supplies quotas and object disposal.
package media

import (
	"context"
	"crypto/subtle"
	"errors"
	"time"
)

var (
	Limit   = errors.New("image limit reached")
	Expired = errors.New("completed unexpired upload required")
	Missing = errors.New("upload not found")
)

type Product struct {
	Shop, ID  string
	MaxImages int
}
type Ticket struct {
	ID, TokenHash string
	Expires       time.Time
}
type Image struct {
	ID                      string
	Position, Width, Height int
	SizeBytes               int64
}
type Upload struct {
	Status, MediaID string
	Expires         time.Time
}
type Store interface {
	Capacity(context.Context, Product) (int, int64, error)
	ReserveImage(context.Context, Product, Ticket) error
	LockImage(context.Context, Product, string) (Upload, error)
	Attached(context.Context, string) (Image, error)
	Position(context.Context, Product) (int, int, error)
	BindImage(context.Context, Product, string, string, Image) (Image, error)
	DetachImage(context.Context, Product, string) (string, error)
	ExpireImages(context.Context) ([]string, error)
}

func Pending(status string, expiry, now time.Time) bool {
	return status == "pending" && now.Before(expiry)
}
func Authorized(status string, expiry, now time.Time, expected, actual string) bool {
	return Pending(status, expiry, now) && expected != "" && subtle.ConstantTimeCompare([]byte(expected), []byte(actual)) == 1
}
func Prepare(ctx context.Context, s Store, p Product, t Ticket, authorize func(int64) error) error {
	count, used, err := s.Capacity(ctx, p)
	if err != nil {
		return err
	}
	if count >= p.MaxImages {
		return Limit
	}
	if authorize != nil {
		if err = authorize(used); err != nil {
			return err
		}
	}
	return s.ReserveImage(ctx, p, t)
}
func Attach(ctx context.Context, s Store, p Product, upload string, now func() time.Time, newID func() string) (Image, error) {
	u, err := s.LockImage(ctx, p, upload)
	if err != nil {
		return Image{}, err
	}
	if u.Status == "attached" {
		return s.Attached(ctx, u.MediaID)
	}
	if u.Status != "uploaded" || u.MediaID == "" || !now().Before(u.Expires) {
		return Image{}, Expired
	}
	count, pos, err := s.Position(ctx, p)
	if err != nil {
		return Image{}, err
	}
	if count >= p.MaxImages {
		return Image{}, Limit
	}
	return s.BindImage(ctx, p, upload, u.MediaID, Image{ID: newID(), Position: pos})
}

// Standalone retains unreferenced objects for its worker. Platform deletion
// creates durable object deletion jobs through its existing database triggers.
func Delete(ctx context.Context, s Store, p Product, image string, retire func(string) error) error {
	id, err := s.DetachImage(ctx, p, image)
	if err != nil || retire == nil {
		return err
	}
	return retire(id)
}
func Cleanup(ctx context.Context, s Store, retire func(string) error) error {
	ids, err := s.ExpireImages(ctx)
	if err != nil || retire == nil {
		return err
	}
	for _, id := range ids {
		if err := retire(id); err != nil {
			return err
		}
	}
	return nil
}
