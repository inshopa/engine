package inventory

import (
	"context"
	"time"
)

type Rule struct {
	Shop, Variant                 string
	Active, Enabled, Low          bool
	Available, Threshold, Episode int64
}
type Alerts interface {
	SetEpisode(context.Context, Rule) error
	OpenEpisode(context.Context, Rule, string) (time.Time, error)
}

// Evaluate runs under the inventory and rule locks. A restock re-arms the
// rule. Keep the episode, stock event and host notifications in the same tx.
func Evaluate(ctx context.Context, s Alerts, r Rule, newID func() string, notify func(string, time.Time) error) error {
	low, n := NextEpisode(r.Active, r.Enabled, r.Low, r.Available, r.Threshold, r.Episode)
	if low == r.Low {
		return nil
	}
	r.Low, r.Episode = low, n
	if err := s.SetEpisode(ctx, r); err != nil || !low {
		return err
	}
	id := newID()
	created, err := s.OpenEpisode(ctx, r, id)
	if err != nil {
		return err
	}
	return notify(id, created)
}

// AlertRule is scoped to an active variant in the selected product.
type AlertRule struct {
	VariantID string `json:"variant_id"`
	Available int64  `json:"available"`
	Threshold *int64 `json:"threshold"`
	Enabled   bool   `json:"enabled"`
}

// NextEpisode emits one event on entry into a low-stock interval.
func NextEpisode(active, enabled, wasLow bool, available, threshold, episode int64) (bool, int64) {
	low := active && enabled && available <= threshold
	if low && !wasLow {
		episode++
	}
	return low, episode
}
