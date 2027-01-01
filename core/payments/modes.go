package payments

import "slices"

// Mode describes the execution environment. A test flag never implies live credentials.
type Mode struct {
	Provider string
	Name     string
	Test     bool
	Custom   bool
}

func ResolveMode(provider string, test, custom bool) (Mode, bool) {
	m := Mode{Provider: provider, Name: provider, Test: test, Custom: custom}
	if custom {
		if provider == "" || Reserved(provider) {
			return Mode{}, false
		}
		m.Name = "custom"
		if test {
			m.Name = "custom_sandbox"
		}
		return m, true
	}
	switch provider {
	case "saman":
		m.Name = "mock"
		if !test {
			return Mode{}, false
		}
		return m, true
	case "zibal", "zarinpal":
		if test {
			m.Name += "_sandbox"
		}
	case "bale":
		if test {
			m.Name = "bale_test"
		}
	case "snapppay":
		if test {
			m.Name = "snapppay_stage"
		}
	default:
		if test || !Live(provider) {
			return Mode{}, false
		}
	}
	return m, true
}

func Reserved(name string) bool { return name == "saman" || TestMode(name) || Live(name) }

// RequiresBankOrder mirrors the payment_attempts constraint, including mock Saman.
func RequiresBankOrder(provider string) bool { return provider == "saman" || IsBank(provider) }
func ReceiptCandidates(provider string) bool {
	return provider == "digipay" || provider == "behpardakht"
}
func PostReturn(provider string) bool {
	return ReceiptCandidates(provider) || provider == "snapppay" || provider == "snapppay_stage"
}

func IsBank(mode string) bool {
	switch mode {
	case "parsian", "sadad", "pasargad", "behpardakht", "irankish":
		return true
	}
	return false
}
func LiveModes() []string {
	return []string{"bale", "irankish", "torobpay", "snapppay", "digipay", "zibal", "zarinpal", "payping", "parsian", "sadad", "pasargad", "behpardakht"}
}
func Live(mode string) bool { return slices.Contains(LiveModes(), mode) }
func TestMode(mode string) bool {
	switch mode {
	case "mock", "zibal_sandbox", "zarinpal_sandbox", "snapppay_stage", "bale_test", "custom_sandbox":
		return true
	}
	return false
}
func NeedsBasket(provider string) bool {
	switch provider {
	case "digipay", "snapppay", "torobpay", "payping", "pasargad":
		return true
	}
	return false
}

// BuiltinMode decodes a persisted built-in mode without falling back to live.
func BuiltinMode(name string) (Mode, bool) {
	if name == "mock" {
		return ResolveMode("saman", true, false)
	}
	for _, provider := range LiveModes() {
		if m, ok := ResolveMode(provider, TestMode(name), false); ok && m.Name == name {
			return m, true
		}
	}
	return Mode{}, false
}
