package host

import (
	"net/http"

	"inshopa.ir/engine/commercepg"
)

func (r *request) overview(w http.ResponseWriter) {
	out, err := commercepg.New(r.DB).Overview(r.Context(), r.scope)
	if err != nil {
		fail(w, r.Request, err)
		return
	}
	out.ShopID = r.shop
	send(w, 200, out)
}
