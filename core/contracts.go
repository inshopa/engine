// Package core coordinates commerce operations in the caller's process.
// Domain packages do not know about the host, HTTP or SQL.
package core

import "context"

// Within invokes the callback once per transaction attempt with fresh,
// authorized dependencies. The callback never contacts external providers.
type Within[T any] func(context.Context, func(T) error) error

// Run exposes a result only when its transaction has committed.
func Run[T, R any](ctx context.Context, within Within[T], op func(context.Context, T) (R, error)) (R, error) {
	var result R
	err := within(ctx, func(store T) error {
		v, err := op(ctx, store)
		result = v
		return err
	})
	if err != nil {
		var zero R
		return zero, err
	}
	return result, nil
}
