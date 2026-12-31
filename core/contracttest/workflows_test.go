package contracttest

import (
	"context"
	"testing"
	"time"

	"inshopa.ir/engine/core/events"
	"inshopa.ir/engine/core/media"
	"inshopa.ir/engine/core/payments"
	"inshopa.ir/engine/core/reports"
)

func TestWorkAfterAmbiguousProviderCall(t *testing.T) {
	for _, kind := range []string{"payment", "refund", "cancel"} {
		if step := payments.NextWork(kind, "unknown", false, true); step != "stop" {
			t.Fatal(kind, step)
		}
		want := kind + "-inquiry"
		if kind == "payment" {
			want = "inquiry"
		}
		if step := payments.NextWork(kind, "unknown", true, false); step != want {
			t.Fatal(kind, step)
		}
	}
	if payments.CanStart("unknown", false) || payments.CanStart("pending", true) || !payments.CanStart("initiating", false) {
		t.Fatal("initiation replay")
	}
	if payments.CanPoll("behpardakht", true, false) || !payments.CanPoll("behpardakht", true, true) || payments.CanPoll("zibal", false, false) {
		t.Fatal("insufficient evidence")
	}
	if payments.RetryDelay(500, 15*time.Minute) != 15*time.Minute || events.Backoff(1) != 2*time.Second {
		t.Fatal("retry bounds")
	}
}

func TestIndependentReportCalendar(t *testing.T) {
	v, err := reports.Calendar("2026-11-10", "2026-11-10", true, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))
	if err != nil || v.StartsAt.Format(time.RFC3339) != "2026-11-09T20:30:00Z" {
		t.Fatal(v, err)
	}
	if _, err = reports.Calendar("2026-11-10", "2026-11-09", true, instant); err != reports.ErrDates {
		t.Fatal(err)
	}
}

type images struct {
	media.Store
	count, created int
	upload         media.Upload
}

func (s *images) Capacity(context.Context, media.Product) (int, int64, error) {
	return s.count, 30, nil
}
func (s *images) ReserveImage(context.Context, media.Product, media.Ticket) error {
	s.created++
	return nil
}
func (s *images) LockImage(context.Context, media.Product, string) (media.Upload, error) {
	return s.upload, nil
}
func (s *images) Attached(context.Context, string) (media.Image, error) {
	return media.Image{ID: "first"}, nil
}
func (s *images) Position(context.Context, media.Product) (int, int, error) { return s.count, 2, nil }
func (s *images) BindImage(_ context.Context, _ media.Product, _, _ string, img media.Image) (media.Image, error) {
	s.count++
	s.upload.Status = "attached"
	return img, nil
}
func (s *images) DetachImage(context.Context, media.Product, string) (string, error) {
	return "object", nil
}
func (s *images) ExpireImages(context.Context) ([]string, error) { return []string{"expired"}, nil }

func TestIndependentMediaLifecycle(t *testing.T) {
	ctx := t.Context()
	s := &images{upload: media.Upload{MediaID: "object", Status: "uploaded", Expires: instant}}
	p := media.Product{ID: "p", Shop: "one", MaxImages: 1}
	if err := media.Prepare(ctx, s, p, media.Ticket{}, func(used int64) error {
		if used != 30 {
			t.Fatal(used)
		}
		return nil
	}); err != nil || s.created != 1 {
		t.Fatal(err)
	}
	attach := func() (media.Image, error) {
		return media.Attach(ctx, s, p, "upload", func() time.Time { return instant }, func() string { return "first" })
	}
	if _, err := attach(); err != media.Expired {
		t.Fatal(err)
	}
	s.upload.Expires = instant.Add(time.Second)
	for range 2 {
		v, err := attach()
		if err != nil || v.ID != "first" {
			t.Fatal(v, err)
		}
	}
	if s.count != 1 || media.Prepare(ctx, s, p, media.Ticket{}, nil) != media.Limit {
		t.Fatal("limit/replay")
	}
	var retired []string
	retire := func(id string) error { retired = append(retired, id); return nil }
	if media.Delete(ctx, s, p, "first", retire) != nil || media.Cleanup(ctx, s, retire) != nil || len(retired) != 2 || retired[0] != "object" || retired[1] != "expired" {
		t.Fatal(retired)
	}
}
