package reconcile

import (
	"context"
	"inshopa.ir/engine/providers/snapppay"
	"time"
)

// Method describes an already authorized gateway. Hosts retain its credentials.
type Method struct{ Provider, Mode, ID string }

func SelectMethod(methods []Method, requested string, problem func(int, string, string) error) (Method, error) {
	if requested == "" && len(methods) > 1 {
		return Method{}, problem(422, "PAYMENT_METHOD_REQUIRED", "errors.payment_method_required")
	}
	for _, m := range methods {
		if requested == "" || m.Provider == requested {
			return m, nil
		}
	}
	return Method{}, problem(409, "GATEWAY_NOT_READY", "errors.gateway_not_ready")
}

// Offer is advisory. Start still checks eligibility independently.
func Offer(ctx context.Context, client snapppay.Client, base string, c snapppay.Credentials, total int64) *snapppay.Offer {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	session, err := client.Login(ctx, base, c)
	if err != nil {
		return nil
	}
	offer, err := session.Eligible(ctx, total)
	if err != nil || !offer.Eligible {
		return nil
	}
	return &offer
}

func RetryMethods(methods []Method, total int64, offer func(Method) *snapppay.Offer) ([]string, *snapppay.Offer) {
	names := []string{}
	var result *snapppay.Offer
	for _, m := range methods {
		if !AcceptsAmount(m.Mode, total) {
			continue
		}
		if m.Provider == "snapppay" {
			result = offer(m)
			if result == nil {
				continue
			}
		}
		names = append(names, m.Provider)
	}
	return names, result
}
