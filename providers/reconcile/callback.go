package reconcile

import (
	"net/url"
	"strconv"

	"inshopa.ir/engine/core/payments"
	"inshopa.ir/engine/providers/bankipg"
	"inshopa.ir/engine/providers/snapppay"
)

// Callback is formed only from the attempt behind the authenticated route.
// The form carries candidates, never a settlement outcome.
type Callback struct {
	Mode, Attempt, Status, Reference string
	Amount, BankOrder, Receipt       int64
}
type ReturnAction uint8

const (
	PollSaved ReturnAction = iota
	VerifyMellat
	VerifyDigi
	VerifySnapp
	VerifyPayping
)

type ReturnEvidence struct {
	Action    ReturnAction
	Fields    url.Values
	Candidate string
	Receipt   int64
	Late      bool
}

// Run orders the durable handoff and follow-up. Persist must commit before Check.
// The standalone host can wake a leased job atomically with the saved evidence.
type CallbackHost struct {
	BindZibal func(string) error
	Persist   func(ReturnEvidence) error
	Check     func(ReturnEvidence) error
}

// Work derives the built-in worker action from durable evidence. The host
// supplies the locked claim, outbound operation and settlement transaction.
func (a Callback) Work(hasEvidence bool) payments.PaymentWork {
	bound := a.Reference != ""
	return payments.PaymentWork{Status: a.Status, BoundReference: bound, CanInquire: payments.CanPoll(a.Mode, bound, a.Receipt > 0), HasCallback: hasEvidence, VerifyWithoutReference: a.Mode == "digipay", ReplayLocalMock: a.Mode == "mock"}
}

func (a Callback) Run(method string, form, post url.Values, h CallbackHost) error {
	for _, vs := range form {
		if len(vs) != 1 {
			return ErrInvalidReturn
		}
	}
	work := a.Work(false)
	v := ReturnEvidence{Late: work.CanRecheck(), Fields: url.Values{}}
	terminal := a.Status == "verified" || a.Status == "failed" && !v.Late
	keep := func(keys ...string) {
		for _, key := range keys {
			v.Fields.Set(key, form.Get(key))
		}
	}
	switch a.Mode {
	case "bale", "bale_test", "saman":
		return ErrInvalidReturn
	case "behpardakht":
		code := form.Get("ResCode")
		if code != "0" {
			if code != "" {
				n, err := strconv.ParseUint(code, 10, 32)
				if err != nil || n == 0 || strconv.FormatUint(n, 10) != code {
					return ErrInvalidReturn
				}
			}
			if form.Has("SaleReferenceId") {
				raw := form.Get("SaleReferenceId")
				n, err := strconv.ParseInt(raw, 10, 64)
				if err != nil || n < 0 || strconv.FormatInt(n, 10) != raw || n > 0 && a.Receipt != 0 && a.Receipt != n {
					return ErrInvalidReturn
				}
			}
			if form.Has("RefId") && a.Reference != "" && form.Get("RefId") != a.Reference ||
				form.Has("SaleOrderId") && form.Get("SaleOrderId") != strconv.FormatInt(a.BankOrder, 10) {
				return ErrInvalidReturn
			}
			if code == "" && (form.Has("ResCode") || form.Has("RefId") || form.Has("SaleOrderId") || form.Has("SaleReferenceId")) {
				return ErrInvalidReturn
			}
			if a.Receipt == 0 {
				return nil
			}
			break
		}
		token := a.Reference
		if token == "" && a.Status == "unknown" {
			token = form.Get("RefId")
		}
		n, valid := MellatReceipt(form, a.BankOrder, token, a.Receipt)
		if !valid || !bankipg.ValidMellatToken(token) {
			return ErrInvalidReturn
		}
		if a.Receipt == 0 {
			v.Action = VerifyMellat
			keep("RefId", "ResCode", "SaleOrderId", "SaleReferenceId")
			v.Receipt = n
			v.Candidate = token + ":" + form.Get("SaleReferenceId")
		}
	case "digipay":
		if form.Get("result") != "SUCCESS" {
			return nil
		}
		code, ok := DigiTracking(form, a.Attempt, a.Amount)
		if !ok {
			return ErrInvalidReturn
		}
		v.Action, v.Candidate = VerifyDigi, code
		keep("result", "providerId", "trackingCode", "amount", "type")
	case "snapppay", "snapppay_stage":
		if !snapppay.ValidReturn(form, a.Attempt, a.Amount) {
			return ErrInvalidReturn
		}
		if !v.Late && form.Get("state") == "OK" {
			v.Action = VerifySnapp
			keep("state", "transactionId", "amount")
		}
	case "zibal", "zibal_sandbox":
		ref, err := ZibalCandidate(form, a.Attempt, a.Reference)
		if err != nil {
			return err
		}
		if !terminal && a.Reference == "" {
			if ref == "" {
				return nil
			}
			if a.Status != "unknown" {
				return ErrWrongReference
			}
			if err := h.BindZibal(ref); err != nil {
				return err
			}
		}
	case "zarinpal", "zarinpal_sandbox":
		if err := Authority(form, a.Reference); err != nil {
			return err
		}
	case "payping":
		n, err := PaypingReceipt(form, post, a.Reference)
		if err != nil {
			return err
		}
		if n > 0 {
			v.Action, v.Receipt = VerifyPayping, n
			v.Fields.Set("paymentCode", a.Reference)
			v.Fields.Set("paymentRefId", strconv.FormatInt(n, 10))
		}
	}
	if payments.PostReturn(a.Mode) && method != "POST" && !(a.Mode == "behpardakht" && form.Get("ResCode") != "0") {
		return ErrInvalidReturn
	}
	if terminal || a.Status == "initiating" {
		return nil
	}
	if v.Action != PollSaved {
		if err := h.Persist(v); err != nil {
			return err
		}
		if a.Reference == "" && (v.Action == VerifyMellat || v.Action == VerifySnapp) {
			return nil
		}
	}
	return h.Check(v)
}
