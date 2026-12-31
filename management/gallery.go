package management

import (
	"database/sql"
	"inshopa.ir/engine/core/media"
	"net/http"
	"time"
)

type ImageStore interface {
	media.Store
	Gallery
}
type ImageTx struct {
	Store     ImageStore
	MaxImages int
	Authorize func(int64) error
	Retire    func(string) error
}
type UploadToken struct{ Hash, Public string }
type ImageHost[P any] struct {
	Owner    func(*http.Request) (P, error)
	Ready    func(P) bool
	Mock     bool
	Lifetime time.Duration
	Token    func(P, string, time.Time) (UploadToken, error)
	Check    func(P, string) error
	Lock     func(P, *http.Request, func(ImageTx) error) error
}

func (s Panel[P, T, G, R]) prepare(w http.ResponseWriter, r *http.Request) {
	h := s.Images
	p, e := h.Owner(r)
	if e != nil {
		s.Fail(w, r, e)
		return
	}
	if !h.Ready(p) {
		s.Fail(w, r, s.Error(503, "MEDIA_PROVIDER_REQUIRED", "errors.media_provider_required"))
		return
	}
	id, expires := s.NewID(), time.Now().UTC().Add(h.Lifetime)
	var token UploadToken
	e = h.Lock(p, r, func(tx ImageTx) error {
		var err error
		token, err = h.Token(p, id, expires)
		if err != nil {
			return err
		}
		product := media.Product{Shop: s.Scope(p, r), ID: r.PathValue("productId"), MaxImages: tx.MaxImages}
		return media.Prepare(r.Context(), tx.Store, product, media.Ticket{ID: id, Expires: expires, TokenHash: token.Hash}, tx.Authorize)
	})
	if e == media.Limit {
		e = s.Error(409, "IMAGE_LIMIT_REACHED", "errors.image_limit_reached")
	}
	path := "/v1/media/uploads/"
	if h.Mock {
		path = "/v1/mock-media/uploads/"
	}
	s.result(w, r, 201, map[string]any{"upload_id": id, "upload_url": path + id, "method": "PUT", "headers": map[string]string{"X-Upload-Token": token.Public}, "expires_at": expires, "maximum_input_bytes": 10000000, "local_object_store_mock": h.Mock}, e)
}

func (s Panel[P, T, G, R]) image(w http.ResponseWriter, r *http.Request) {
	h := s.Images
	p, e := h.Owner(r)
	if e != nil {
		s.Fail(w, r, e)
		return
	}
	var b struct {
		Upload string `json:"upload_id"`
	}
	var patch ImagePatch
	switch r.Method {
	case "POST":
		if !s.Decode(w, r, &b) {
			return
		}
		if b.Upload == "" {
			s.Fail(w, r, s.Error(400, "INVALID_BODY", "errors.invalid_body"))
			return
		}
		if h.Check != nil {
			if err := h.Check(p, b.Upload); err != nil {
				s.Fail(w, r, err)
				return
			}
		}
	case "PATCH":
		if !s.Decode(w, r, &patch) {
			return
		}
		if !patch.Valid() {
			s.Fail(w, r, s.Error(422, "INVALID_PRODUCT", "errors.invalid_product"))
			return
		}
	}
	ctx := r.Context()
	shop, pid, image := s.Scope(p, r), r.PathValue("productId"), r.PathValue("imageId")
	var out ProductImage
	e = h.Lock(p, r, func(tx ImageTx) error {
		product := media.Product{Shop: shop, ID: pid, MaxImages: tx.MaxImages}
		switch r.Method {
		case "DELETE":
			err := media.Delete(ctx, tx.Store, product, image, tx.Retire)
			if err == sql.ErrNoRows {
				return s.Error(404, "IMAGE_NOT_FOUND", "errors.image_not_found")
			}
			return err
		case "PATCH":
			return patch.Apply(ctx, tx.Store, shop, pid, image, s.Error)
		}
		v, err := media.Attach(ctx, tx.Store, product, b.Upload, time.Now, s.NewID)
		switch err {
		case media.Missing:
			return s.Error(404, "UPLOAD_NOT_FOUND", "errors.upload_not_found.foreign_product")
		case media.Expired:
			return s.Error(409, "UPLOAD_EXPIRED", "errors.upload_expired.completed_image_required")
		case media.Limit:
			return s.Error(409, "IMAGE_LIMIT_REACHED", "errors.image_limit_reached")
		}
		out = ProductImage{ID: v.ID, URL: "/v1/media/" + v.ID, Position: v.Position, Width: v.Width, Height: v.Height, SizeBytes: v.SizeBytes}
		return err
	})
	switch r.Method {
	case "DELETE":
		s.result(w, r, 200, map[string]bool{"deleted": true}, e)
	case "PATCH":
		s.result(w, r, 204, nil, e)
	case "POST":
		s.result(w, r, 201, out, e)
	}
}
