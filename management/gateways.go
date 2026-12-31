package management

import (
	"net/http"
	"time"
)

// Hosts may extend the input with their own credential fields. An operator-
// provisioned host only decodes GatewayInput and rejects credential overrides.
type GatewayInput struct {
	Provider                      string `json:"provider"`
	TestMode                      bool   `json:"test_mode"`
	SellerResponsibilityConfirmed bool   `json:"seller_responsibility_confirmed"`
}
type GatewayVersion struct {
	ID, Provider, Mode, Status string
	Created                    time.Time
	ApprovedHost               *string
}
type Method struct {
	Provider string `json:"provider"`
	Enabled  bool   `json:"enabled"`
	Version  string `json:"version_id"`
	Status   string `json:"status"`
}
type GatewayList struct {
	Versions     []GatewayVersion
	Methods      []Method
	Capabilities map[string]any
	Hostname     string
}
type CreatedGateway struct {
	GatewayVersion
	ConnectionKey string
}
type GatewayHost[P, G any] struct {
	Authorize func(*http.Request) (P, error)
	List      func(P, *http.Request) (GatewayList, error)
	Create    func(P, *http.Request, G) (CreatedGateway, error)
	Toggle    func(P, *http.Request, string, bool) error
}

func (g GatewayVersion) masked() map[string]any {
	v := map[string]any{"id": g.ID, "provider": g.Provider, "provider_mode": g.Mode, "status": g.Status, "credentials": "********", "approved_host": g.ApprovedHost}
	if !g.Created.IsZero() {
		v["created_at"] = g.Created
	}
	return v
}
func (s Panel[P, T, G, R]) gateway(w http.ResponseWriter, r *http.Request) {
	h := s.Gateways
	p, e := h.Authorize(r)
	if e != nil {
		s.Fail(w, r, e)
		return
	}
	switch r.Method {
	case "PATCH":
		var b struct {
			Enabled *bool `json:"enabled"`
		}
		if !s.Decode(w, r, &b) {
			return
		}
		if b.Enabled == nil {
			s.Fail(w, r, s.Error(422, "INVALID_GATEWAY", "errors.invalid_gateway"))
			return
		}
		name := r.PathValue("provider")
		err := h.Toggle(p, r, name, *b.Enabled)
		s.result(w, r, 200, map[string]any{"provider": name, "enabled": *b.Enabled}, err)
	case "POST":
		var b G
		if !s.Decode(w, r, &b) {
			return
		}
		g, err := h.Create(p, r, b)
		if err != nil {
			s.Fail(w, r, err)
			return
		}
		out := g.masked()
		out["local_test_only"] = g.Status == "test_ready"
		if g.ConnectionKey != "" {
			out["connection_key"] = g.ConnectionKey
		}
		s.JSON(w, 201, out)
	default:
		list, err := h.List(p, r)
		if err != nil {
			s.Fail(w, r, err)
			return
		}
		versions := make([]map[string]any, 0, len(list.Versions))
		for _, v := range list.Versions {
			versions = append(versions, v.masked())
		}
		if list.Methods == nil {
			list.Methods = []Method{}
		}
		s.JSON(w, 200, map[string]any{"payment_methods": list.Methods, "gateway_versions": versions, "capabilities": list.Capabilities, "expected_hostname": list.Hostname})
	}
}
