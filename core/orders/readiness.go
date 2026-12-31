package orders

type Readiness struct {
	Products bool     `json:"products"`
	Shipping bool     `json:"shipping"`
	Methods  []string `json:"methods"`
}

func (v Readiness) Ready() bool { return v.Products && v.Shipping && len(v.Methods) > 0 }

// Assess uses the host's city catalog and already authorized methods.
// Host account, domain and platform policies remain separate.
func Assess(products, shipping bool, province, city string, validCity func(string, string) bool, methods []string) Readiness {
	return Readiness{Products: products, Shipping: shipping && validCity(province, city), Methods: methods}
}
