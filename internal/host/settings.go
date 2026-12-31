package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"inshopa.ir/engine/commercepg"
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
func (r *request) shipping() (any, error) {
	ctx := r.Context()
	if r.Method == "GET" {
		v, ok, e := management.ShippingState(ctx, commercepg.New(r.DB), r.scope)
		if !ok {
			return object{"configured": false}, e
		}
		return v, e
	}
	var b management.ShippingChange
	if r.read(&b) != nil {
		return nil, invalid
	}
	if !b.Valid(r.City) {
		return nil, problem(422, "INVALID_SHIPPING", "")
	}
	return b.Shipping, r.atomic(func() error {
		if _, e := r.tx.ExecContext(ctx, "SELECT 1 FROM shops WHERE id=$1 FOR UPDATE", r.shop); e != nil {
			return e
		}
		return b.Apply(ctx, r.Store, r.scope, problem)
	})
}
func (r *request) gateways() (any, error) {
	ctx := r.Context()
	switch r.Method {
	case "PATCH":
		var b struct {
			Enabled *bool `json:"enabled"`
		}
		if r.read(&b) != nil {
			return nil, invalid
		}
		if b.Enabled == nil {
			return nil, problem(422, "INVALID_GATEWAY", "")
		}
		name := r.PathValue("provider")
		g, ok := r.config.Gateways[name]
		if !ok {
			return nil, sql.ErrNoRows
		}
		return object{"provider": name, "enabled": *b.Enabled}, r.atomic(func() error {
			return r.exec("UPDATE gateway_settings SET enabled=$3 WHERE shop_id=$1 AND provider=$2 AND current AND (NOT $3 OR fingerprint=$4)", r.scope, name, *b.Enabled, g.fingerprint())
		})
	case "POST":
		// The operator provisions provider secrets. Bind the new version without accepting arbitrary endpoint or credential overrides.
		var b struct {
			Provider  string `json:"provider"`
			Test      bool   `json:"test_mode"`
			Confirmed bool   `json:"seller_responsibility_confirmed"`
		}
		if r.read(&b) != nil {
			return nil, invalid
		}
		g, ok := r.config.Gateways[b.Provider]
		if !ok || b.Test != g.Sandbox || (!b.Confirmed && !g.Sandbox) {
			return nil, problem(422, "INVALID_GATEWAY", "")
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
		return object{"id": id, "provider": b.Provider, "credentials": "********", "status": status, "provider_mode": g.mode(b.Provider), "local_test_only": g.Sandbox}, err
	}
	rows, err := r.DB.QueryContext(ctx, "SELECT id,provider,enabled,created_at,current,mode FROM gateway_settings WHERE shop_id=$1 ORDER BY created_at DESC,id", r.scope)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	methods, versions := []object{}, []object{}
	for rows.Next() {
		var id, p, mode string
		var enabled, current bool
		var created time.Time
		if err = rows.Scan(&id, &p, &enabled, &created, &current, &mode); err != nil {
			return nil, err
		}
		status := "connected"
		if mode == "mock" || mode == "custom_sandbox" || mode != p && mode != "custom" {
			status = "test_ready"
		}
		versions = append(versions, object{"id": id, "provider": p, "credentials": "********", "created_at": created, "status": status, "provider_mode": mode})
		if current {
			methods = append(methods, object{"provider": p, "enabled": enabled, "version_id": id, "status": status})
		}
	}
	return object{"payment_methods": methods, "gateway_versions": versions, "capabilities": object{"local_gateway_testing": true, "self_service_connection": false}}, rows.Err()
}
