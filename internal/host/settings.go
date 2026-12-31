package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"inshopa.ir/engine/management"
)

// Initial values only. Restarts must not undo changes made by a shop.
func (s *Server) bootstrap() error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	for shop, c := range s.Config.Shops {
		var sid string
		if e = tx.QueryRowContext(ctx, "SELECT commerce_id FROM shops WHERE id=$1 FOR UPDATE", shop).Scan(&sid); e != nil {
			return fmt.Errorf("configured shop %s: %w", shop, e)
		}
		v := c.Shipping
		if v.OriginProvince != "" && v.OriginCity != "" {
			if v.Coverage == "" || v.Coverage == "all" {
				v.Coverage = "iran"
			}
			if _, e = tx.ExecContext(ctx, "INSERT INTO shipping_settings(shop_id,origin_province,origin_city,coverage,local_fee_irr,other_fee_irr) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING", sid, v.OriginProvince, v.OriginCity, v.Coverage, v.LocalFeeIrr, v.OtherFeeIrr); e != nil {
				return e
			}
		}
		for name, g := range c.Gateways {
			if _, e = tx.ExecContext(ctx, "INSERT INTO gateway_settings(shop_id,provider,fingerprint,mode) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING", sid, name, g.fingerprint(), g.mode(name)); e != nil {
				return e
			}
			if _, e = tx.ExecContext(ctx, "UPDATE gateway_settings SET fingerprint=$3,mode=$4 WHERE shop_id=$1 AND provider=$2 AND fingerprint IS NULL", sid, name, g.fingerprint(), g.mode(name)); e != nil {
				return e
			}
		}
	}
	return tx.Commit()
}
func (g Gateway) fingerprint() string { raw, _ := json.Marshal(g); return digest(string(raw)) }
func (g Gateway) mode(name string) string {
	if g.Endpoint != "" {
		if g.Sandbox {
			return "custom_sandbox"
		}
		return "custom"
	}
	if name == "saman" {
		return "mock"
	}
	if g.Sandbox {
		switch name {
		case "zibal", "zarinpal":
			return name + "_sandbox"
		case "bale":
			return "bale_test"
		case "snapppay":
			return "snapppay_stage"
		}
	}
	return name
}
func (r *request) lockShipping(_ *http.Request, fn func(management.ShippingStore) error) error {
	return r.atomic(func() error {
		if _, err := r.tx.ExecContext(r.Context(), "SELECT 1 FROM shops WHERE id=$1 FOR UPDATE", r.shop); err != nil {
			return err
		}
		return fn(r.Store)
	})
}
func (r *request) toggleGateway(_ *http.Request, name string, enabled bool) error {
	g, ok := r.config.Gateways[name]
	if !ok {
		return sql.ErrNoRows
	}
	return r.atomic(func() error {
		return r.exec("UPDATE gateway_settings SET enabled=$3 WHERE shop_id=$1 AND provider=$2 AND current AND (NOT $3 OR fingerprint=$4)", r.scope, name, enabled, g.fingerprint())
	})
}
func (r *request) createGateway(_ *http.Request, b management.GatewayInput) (management.CreatedGateway, error) {
	ctx := r.Context()
	g, ok := r.config.Gateways[b.Provider]
	if !ok || b.TestMode != g.Sandbox || (!b.SellerResponsibilityConfirmed && !g.Sandbox) {
		return management.CreatedGateway{}, problem(422, "INVALID_GATEWAY", "")
	}
	id := uuid()
	status := "connected"
	if g.Sandbox {
		status = "test_ready"
	}
	err := r.atomic(func() error {
		if _, e := r.tx.ExecContext(ctx, "SELECT 1 FROM shops WHERE id=$1 FOR UPDATE", r.shop); e != nil {
			return e
		}
		if _, e := r.tx.ExecContext(ctx, "UPDATE gateway_settings SET current=false,enabled=false WHERE shop_id=$1 AND provider=$2 AND current", r.scope, b.Provider); e != nil {
			return e
		}
		return r.exec("INSERT INTO gateway_settings(shop_id,id,provider,fingerprint,mode) VALUES($1,$2,$3,$4,$5)", r.scope, id, b.Provider, g.fingerprint(), g.mode(b.Provider))
	})
	return management.CreatedGateway{GatewayVersion: management.GatewayVersion{ID: id, Provider: b.Provider, Status: status, Mode: g.mode(b.Provider)}}, err
}
func (r *request) listGateways(_ *http.Request) (management.GatewayList, error) {
	ctx := r.Context()
	rows, err := r.DB.QueryContext(ctx, "SELECT id,provider,enabled,created_at,current,mode FROM gateway_settings WHERE shop_id=$1 ORDER BY created_at DESC,id", r.scope)
	if err != nil {
		return management.GatewayList{}, err
	}
	defer rows.Close()
	out := management.GatewayList{Capabilities: object{"local_gateway_testing": true, "self_service_connection": false}}
	for rows.Next() {
		var id, p, mode string
		var enabled, current bool
		var created time.Time
		if err = rows.Scan(&id, &p, &enabled, &created, &current, &mode); err != nil {
			return management.GatewayList{}, err
		}
		status := "connected"
		if mode == "mock" || mode == "custom_sandbox" || mode != p && mode != "custom" {
			status = "test_ready"
		}
		out.Versions = append(out.Versions, management.GatewayVersion{ID: id, Provider: p, Created: created, Status: status, Mode: mode})
		if current {
			out.Methods = append(out.Methods, management.Method{Provider: p, Enabled: enabled, Version: id, Status: status})
		}
	}
	return out, rows.Err()
}
