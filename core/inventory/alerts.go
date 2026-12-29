package inventory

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
