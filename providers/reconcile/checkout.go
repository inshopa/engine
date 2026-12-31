package reconcile

import (
	"context"
	"encoding/json"
	"errors"
	"inshopa.ir/engine/core/orders"
	"inshopa.ir/engine/providers/bankipg"
	"inshopa.ir/engine/providers/digipay"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

func BankInstruction(order, amount int64, callback string) (bankipg.Payment, error) {
	if order <= 0 || amount <= 0 {
		return bankipg.Payment{}, errors.New("invalid bank payment binding")
	}
	return bankipg.Payment{OrderID: order, Amount: amount, Callback: callback}, nil
}

// DigiTracking extracts a candidate only. Settlement requires successful Verify.
func DigiTracking(form url.Values, attempt string, amount int64) (string, bool) {
	for _, key := range []string{"result", "providerId", "amount", "type", "trackingCode"} {
		if len(form[key]) != 1 {
			return "", false
		}
	}
	code := form.Get("trackingCode")
	return code, form.Get("result") == "SUCCESS" && form.Get("providerId") == attempt && form.Get("amount") == strconv.FormatInt(amount, 10) && form.Get("type") == "13" && digipay.ValidTracking(code)
}
func DeliverDigi(ctx context.Context, c digipay.Client, cred digipay.Credentials, order, reference string, date int64, rows []orders.Item) error {
	if !digipay.ValidTracking(reference) || date <= 0 || order == "" || len(rows) == 0 {
		return errors.New("invalid delivery evidence")
	}
	products := make([]string, 0, len(rows))
	for _, v := range rows {
		var opts map[string]string
		if e := json.Unmarshal(v.Options, &opts); e != nil {
			return e
		}
		labels := make([]string, 0, len(opts))
		for k, val := range opts {
			labels = append(labels, k+" "+val)
		}
		sort.Strings(labels)
		products = append(products, strings.TrimSpace(v.Title+" "+strings.Join(labels, " / ")))
	}
	return c.Deliver(ctx, cred, order, reference, date, products)
}

// MellatReceipt parses a candidate bound to this attempt. Only the provider
// can authenticate it. A saved receipt must never be replaced on replay.
func MellatReceipt(form url.Values, order int64, token string, saved int64) (int64, bool) {
	for _, field := range []string{"RefId", "ResCode", "SaleOrderId", "SaleReferenceId"} {
		if len(form[field]) != 1 {
			return 0, false
		}
	}
	raw := form.Get("SaleReferenceId")
	receipt, err := strconv.ParseInt(raw, 10, 64)
	return receipt, err == nil && receipt > 0 && strconv.FormatInt(receipt, 10) == raw &&
		(saved == 0 || saved == receipt) && form.Get("ResCode") == "0" && order > 0 && form.Get("SaleOrderId") == strconv.FormatInt(order, 10) && token != "" && form.Get("RefId") == token
}
