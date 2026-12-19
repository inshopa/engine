package contracttest

import (
	"context"
	"errors"
	"testing"

	"inshopa.ir/engine/core"
)

func TestCommittedAttemptOnly(t *testing.T) {
	ctx := context.Background()
	aborted := errors.New("commit failed")
	for _, commitErr := range []error{nil, aborted} {
		within := func(_ context.Context, op func(int) error) error {
			if err := op(1); err != nil {
				return err
			}
			if err := op(2); err != nil {
				return err
			}
			return commitErr
		}
		got, err := core.Run(ctx, within, func(_ context.Context, n int) (int, error) { return n, nil })
		if err != commitErr || err == nil && got != 2 || err != nil && got != 0 {
			t.Fatalf("got %d, %v", got, err)
		}
	}
}
