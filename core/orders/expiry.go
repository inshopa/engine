package orders

import (
	"context"
	"errors"
	"time"
)

// Expiry runs against the order lock acquired by the worker.
func Expire(ctx context.Context, status string, deadline, now time.Time, release, expire func(context.Context) error) error {
	if status != "pending" {
		return nil
	}
	if now.Before(deadline) {
		return errors.New("hold deadline has not arrived")
	}
	if err := release(ctx); err != nil {
		return err
	}
	return expire(ctx)
}
