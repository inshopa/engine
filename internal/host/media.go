package host

import (
	"bytes"
	"context"
	"database/sql"
	"inshopa.ir/engine/dashboard"
	"io"
	"net/http"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	pg "inshopa.ir/engine/commercepg"
	"inshopa.ir/engine/management"
)

func (s *Server) images(ctx context.Context, shop, product string) ([]management.ProductImage, error) {
	rows, e := pg.New(s.DB).ListProductImages(ctx, pg.ListProductImagesParams{ShopID: shop, ProductID: product})
	if e != nil {
		return nil, e
	}
	out := make([]management.ProductImage, len(rows))
	for i, x := range rows {
		out[i] = management.ProductImage{ID: x.ID, URL: "/v1/media/" + x.ID, Position: int(x.Position), AltText: x.AltText, Width: int(x.Width), Height: int(x.Height), SizeBytes: x.SizeBytes}
	}
	return out, nil
}
func (r *request) lockProduct() error {
	var id string
	return r.tx.QueryRowContext(r.Context(), "SELECT id FROM products WHERE shop_id=$1 AND id=$2 FOR UPDATE", r.scope, r.PathValue("productId")).Scan(&id)
}
func (r *request) prepareImage() (any, error) {
	if r.storage == nil {
		return nil, problem(503, "MEDIA_PROVIDER_REQUIRED", "")
	}
	uid, token, expires := uuid(), id(), time.Now().UTC().Add(15*time.Minute)
	product := r.PathValue("productId")
	err := r.atomic(func() error {
		if e := r.lockProduct(); e != nil {
			return e
		}
		cap, e := r.MediaReadUploadCapacity(r.Context(), pg.MediaReadUploadCapacityParams{ShopID: r.scope, ProductID: product})
		if e != nil {
			return e
		}
		if cap.ImageCount >= dashboard.MaxImages {
			return problem(409, "IMAGE_LIMIT_REACHED", "")
		}
		if g := r.grant; g != nil {
			token = r.dashboardKey("upload/" + uid)
			if e := r.exec("INSERT INTO dashboard_uploads VALUES($1,$2,$3,$4)", uid, g.ID, g.Actor, expires); e != nil {
				return e
			}
		}
		return r.MediaCreateUpload(r.Context(), pg.MediaCreateUploadParams{UploadID: uid, ShopID: r.scope, ProductID: product, TokenHash: digest(token), ExpiresAt: expires})
	})
	if r.grant != nil {
		token = ""
	}
	return object{"upload_id": uid, "upload_url": "/v1/media/uploads/" + uid, "method": "PUT", "headers": object{"X-Upload-Token": token}, "expires_at": expires, "maximum_input_bytes": dashboard.MaxImageBytes, "local_object_store_mock": false}, err
}
func (s *Server) uploadImage(w http.ResponseWriter, req *http.Request) {
	if s.storage == nil {
		fail(w, req, problem(503, "MEDIA_PROVIDER_REQUIRED", ""))
		return
	}
	ctx := req.Context()
	uid := req.PathValue("uploadId")
	u, e := pg.New(s.DB).MediaReadUpload(ctx, pg.MediaReadUploadParams{UploadID: uid})
	if e != nil || u.Status != "pending" || !time.Now().Before(u.ExpiresAt) || !match(u.TokenHash, digest(req.Header.Get("X-Upload-Token"))) {
		fail(w, req, unauthorized)
		return
	}
	shop := u.ShopID
	raw, e := io.ReadAll(http.MaxBytesReader(w, req.Body, dashboard.MaxImageBytes))
	if e != nil {
		fail(w, req, problem(422, "INVALID_IMAGE", ""))
		return
	}
	data, width, height, e := management.ProcessCatalogImage(raw)
	if e != nil {
		fail(w, req, e)
		return
	}
	mid := uuid()
	key := "catalog/" + shop + "/" + mid + ".jpg"
	o := s.storage
	_, e = o.client.PutObject(ctx, &s3.PutObjectInput{Bucket: &o.bucket, Key: &key, ContentType: aws.String("image/jpeg"), Body: bytes.NewReader(data)})
	if e != nil {
		fail(w, req, e)
		return
	}
	r := request{Server: s, Request: req}
	if a, ok := ctx.Value(actorKey{}).(*request); ok {
		r.grant = a.grant
		r.shop = a.shop
	}
	e = r.atomic(func() error {
		locked, e := r.MediaLockUpload(ctx, pg.MediaLockUploadParams{UploadID: uid})
		if e != nil {
			return e
		}
		if locked.Status != "pending" || !time.Now().Before(locked.ExpiresAt) {
			return conflict
		}
		v := func(s string) sql.NullString { return sql.NullString{String: s, Valid: true} }
		if e := r.MediaCreateS3Object(ctx, pg.MediaCreateS3ObjectParams{MediaID: mid, ShopID: shop, Bucket: v(o.bucket), ObjectKey: v(key), Sha256: v(digest(string(data))), Width: int32(width), Height: int32(height), SizeBytes: int64(len(data))}); e != nil {
			return e
		}
		return r.MediaMarkUploaded(ctx, pg.MediaMarkUploadedParams{UploadID: uid, MediaID: v(mid)})
	})
	if e != nil {
		// A commit acknowledgement can be lost. Never delete an object referenced by a committed row.
		check, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		var kept bool
		if err := s.DB.QueryRowContext(check, "SELECT EXISTS(SELECT FROM media_objects WHERE shop_id=$1 AND id=$2)", shop, mid).Scan(&kept); err == nil && !kept {
			_, _ = o.client.DeleteObject(check, &s3.DeleteObjectInput{Bucket: &o.bucket, Key: &key})
		}
		fail(w, req, e)
		return
	}
	send(w, 200, object{"upload_id": uid, "status": "uploaded", "width": width, "height": height, "size_bytes": len(data)})
}
func (r *request) attachImage() (any, error) {
	var b struct {
		Upload string `json:"upload_id"`
	}
	if r.read(&b) != nil || b.Upload == "" {
		return nil, invalid
	}
	product := r.PathValue("productId")
	if e := r.checkUpload(b.Upload); e != nil {
		return nil, e
	}
	out := management.ProductImage{ID: uuid()}
	out.URL = "/v1/media/" + out.ID
	e := r.atomic(func() error {
		if e := r.lockProduct(); e != nil {
			return e
		}
		ctx := r.Context()
		u, e := r.MediaLockAttachUpload(ctx, pg.MediaLockAttachUploadParams{UploadID: b.Upload, ShopID: r.scope, ProductID: product})
		if e != nil {
			return e
		}
		if u.Status == "attached" {
			row, e := r.MediaGetAttachedImage(ctx, pg.MediaGetAttachedImageParams{MediaID: u.MediaObjectID})
			if e != nil {
				return e
			}
			out.ID = row.PID
			out.URL = "/v1/media/" + row.PID
			out.Position = int(row.Position)
			out.Width = int(row.Width)
			out.Height = int(row.Height)
			out.SizeBytes = row.SizeBytes
			return nil
		}
		if u.Status != "uploaded" || !u.MediaObjectID.Valid || !time.Now().Before(u.ExpiresAt) {
			return conflict
		}
		pos, e := r.MediaReadImagePosition(ctx, pg.MediaReadImagePositionParams{ShopID: r.scope, ProductID: product})
		if e != nil {
			return e
		}
		if pos.ImageCount >= dashboard.MaxImages {
			return problem(409, "IMAGE_LIMIT_REACHED", "")
		}
		mid := u.MediaObjectID.String
		size, e := r.MediaReadDimensions(ctx, pg.MediaReadDimensionsParams{MediaID: mid})
		if e != nil {
			return e
		}
		out.Position = int(pos.Position)
		out.Width = int(size.Width)
		out.Height = int(size.Height)
		out.SizeBytes = size.SizeBytes
		if e := r.MediaAttachImage(ctx, pg.MediaAttachImageParams{ImageID: out.ID, ShopID: r.scope, ProductID: product, MediaID: mid, Position: pos.Position}); e != nil {
			return e
		}
		return r.MediaMarkAttached(ctx, pg.MediaMarkAttachedParams{UploadID: b.Upload})
	})
	return out, e
}
func (r *request) patchImage() (any, error) {
	var in management.ImagePatch
	if r.read(&in) != nil {
		return nil, invalid
	}
	return nil, r.atomic(func() error {
		if e := r.lockProduct(); e != nil {
			return e
		}
		return in.Apply(r.Context(), r.Store, r.scope, r.PathValue("productId"), r.PathValue("imageId"), problem)
	})
}

func (r *request) deleteImage() (any, error) {
	return object{"deleted": true}, r.atomic(func() error {
		if e := r.lockProduct(); e != nil {
			return e
		}
		mid, e := r.MediaDeleteImage(r.Context(), pg.MediaDeleteImageParams{ShopID: r.scope, ProductID: r.PathValue("productId"), ImageID: r.PathValue("imageId")})
		if e != nil {
			return e
		}
		return r.MediaDeleteUploadsForObject(r.Context(), pg.MediaDeleteUploadsForObjectParams{MediaID: sql.NullString{String: mid, Valid: true}})
	})
}

// Delete only unreferenced blobs. Retry on the next pass if object storage is down.
func (s *Server) cleanupImages(ctx context.Context) error {
	if s.storage == nil {
		return nil
	}
	if _, e := s.DB.ExecContext(ctx, "DELETE FROM dashboard_uploads WHERE expires_at<=now()"); e != nil {
		return e
	}
	if _, e := s.DB.ExecContext(ctx, "DELETE FROM media_uploads WHERE status!='attached' AND expires_at<=now()"); e != nil {
		return e
	}
	rows, e := s.DB.QueryContext(ctx, `SELECT id,object_key FROM media_objects m WHERE purpose='product' AND provider='s3' AND bucket=$1 AND NOT EXISTS(SELECT FROM media_uploads WHERE media_object_id=m.id) AND NOT EXISTS(SELECT FROM product_images WHERE media_object_id=m.id) LIMIT 50`, s.storage.bucket)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		var id, key string
		if e := rows.Scan(&id, &key); e != nil {
			return e
		}
		if _, e := s.storage.client.DeleteObject(ctx, &s3.DeleteObjectInput{Key: &key, Bucket: &s.storage.bucket}); e != nil {
			return e
		}
		if _, e := s.DB.ExecContext(ctx, "DELETE FROM media_objects WHERE id=$1", id); e != nil {
			return e
		}
	}
	return rows.Err()
}
func (s *Server) getImage(w http.ResponseWriter, req *http.Request) {
	var shop, key, hash, status string
	var n int64
	if s.storage == nil {
		fail(w, req, sql.ErrNoRows)
		return
	}
	e := s.DB.QueryRowContext(req.Context(), `SELECT s.id,m.object_key,m.sha256,m.size_bytes,p.status FROM product_images i JOIN media_objects m ON (m.shop_id,m.id)=(i.shop_id,i.media_object_id) JOIN products p ON (p.shop_id,p.id)=(i.shop_id,i.product_id) JOIN shops s ON s.commerce_id=i.shop_id WHERE i.id::text=$1 AND m.bucket=$2`, req.PathValue("imageId"), s.storage.bucket).Scan(&shop, &key, &hash, &n, &status)
	cfg, ok := s.Config.Shops[shop]
	actor, _ := req.Context().Value(actorKey{}).(*request)
	if e != nil || !ok || (status != "published" && (actor == nil || actor.grant == nil || actor.shop != shop) && !match("Bearer "+cfg.Key, req.Header.Get("Authorization"))) || req.Header.Get("X-Shop-ID") != "" && req.Header.Get("X-Shop-ID") != shop {
		fail(w, req, sql.ErrNoRows)
		return
	}
	v, e := s.storage.client.GetObject(req.Context(), &s3.GetObjectInput{Bucket: &s.storage.bucket, Key: &key})
	if e != nil {
		fail(w, req, e)
		return
	}
	defer v.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(v.Body, n+1))
	if e != nil || int64(len(raw)) != n || digest(string(raw)) != hash {
		fail(w, req, conflict)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Write(raw)
}
