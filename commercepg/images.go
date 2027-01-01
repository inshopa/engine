package commercepg

import (
	"context"
	"database/sql"
	"strconv"
	"time"

	"inshopa.ir/engine/core/media"
)

func (s Store) Capacity(ctx context.Context, p media.Product) (int, int64, error) {
	v, e := s.MediaReadUploadCapacity(ctx, MediaReadUploadCapacityParams{ShopID: p.Shop, ProductID: p.ID})
	if e != nil {
		return 0, 0, e
	}
	used, e := strconv.ParseInt(v.UsedBytes, 10, 64)
	return int(v.ImageCount), used, e
}
func (s Store) ReserveImage(ctx context.Context, p media.Product, t media.Ticket) error {
	return s.MediaCreateUpload(ctx, MediaCreateUploadParams{UploadID: t.ID, ShopID: p.Shop, ProductID: p.ID, TokenHash: t.TokenHash, ExpiresAt: t.Expires})
}
func (s Store) LockImage(ctx context.Context, p media.Product, id string) (media.Upload, error) {
	u, e := s.MediaLockAttachUpload(ctx, MediaLockAttachUploadParams{UploadID: id, ShopID: p.Shop, ProductID: p.ID})
	if e == sql.ErrNoRows {
		return media.Upload{}, media.Missing
	}
	return media.Upload{Status: u.Status, Expires: u.ExpiresAt, MediaID: u.MediaObjectID.String}, e
}
func (s Store) Attached(ctx context.Context, id string) (media.Image, error) {
	v, e := s.MediaGetAttachedImage(ctx, MediaGetAttachedImageParams{MediaID: sql.NullString{String: id, Valid: true}})
	return media.Image{ID: v.PID, Position: int(v.Position), Width: int(v.Width), Height: int(v.Height), SizeBytes: v.SizeBytes}, e
}
func (s Store) Position(ctx context.Context, p media.Product) (int, int, error) {
	v, e := s.MediaReadImagePosition(ctx, MediaReadImagePositionParams{ShopID: p.Shop, ProductID: p.ID})
	return int(v.ImageCount), int(v.Position), e
}
func (s Store) BindImage(ctx context.Context, p media.Product, upload, mid string, v media.Image) (media.Image, error) {
	if e := s.MediaAttachImage(ctx, MediaAttachImageParams{ShopID: p.Shop, ProductID: p.ID, ImageID: v.ID, Position: int32(v.Position), MediaID: mid}); e != nil {
		return v, e
	}
	if e := s.MediaMarkAttached(ctx, MediaMarkAttachedParams{UploadID: upload}); e != nil {
		return v, e
	}
	size, e := s.MediaReadDimensions(ctx, MediaReadDimensionsParams{MediaID: mid})
	v.Width, v.Height, v.SizeBytes = int(size.Width), int(size.Height), size.SizeBytes
	return v, e
}
func (s Store) DetachImage(ctx context.Context, p media.Product, image string) (string, error) {
	mid, e := s.MediaDeleteImage(ctx, MediaDeleteImageParams{ShopID: p.Shop, ProductID: p.ID, ImageID: image})
	if e != nil {
		return "", e
	}
	return mid, s.MediaDeleteUploadsForObject(ctx, MediaDeleteUploadsForObjectParams{MediaID: sql.NullString{String: mid, Valid: true}})
}
func (s Store) ExpireImages(ctx context.Context) ([]string, error) {
	rows, e := s.q.MediaDeleteExpiredUploads(ctx)
	if e != nil {
		return nil, e
	}
	ids := make([]string, 0, len(rows))
	for _, v := range rows {
		if v.Valid {
			ids = append(ids, v.String)
		}
	}
	return ids, nil
}

// ProcessedUpload describes an already verified object. Call RegisterImage
// inside the host transaction, with no external I/O in the callbacks.
type ProcessedUpload struct {
	UploadID, MediaID, ShopID, Bucket, Key, Digest string
	Width, Height                                  int
	Size                                           int64
}

func (v ProcessedUpload) Response() map[string]any {
	return map[string]any{"upload_id": v.UploadID, "status": "uploaded", "width": v.Width, "height": v.Height, "size_bytes": v.Size}
}
func (s Store) RegisterImage(ctx context.Context, v ProcessedUpload, quota func() error, mock func() error, consume func() error) error {
	u, err := s.MediaLockUpload(ctx, MediaLockUploadParams{UploadID: v.UploadID})
	if err != nil {
		return err
	}
	if !media.Pending(u.Status, u.ExpiresAt, time.Now()) {
		return media.Expired
	}
	if err = quota(); err != nil {
		return err
	}
	value := func(str string) sql.NullString { return sql.NullString{String: str, Valid: true} }
	if v.Bucket == "" && mock != nil {
		err = mock()
	} else {
		err = s.MediaCreateS3Object(ctx, MediaCreateS3ObjectParams{MediaID: v.MediaID, ShopID: v.ShopID, Bucket: value(v.Bucket), ObjectKey: value(v.Key), Sha256: value(v.Digest), Width: int32(v.Width), Height: int32(v.Height), SizeBytes: v.Size})
		if err == nil && consume != nil {
			err = consume()
		}
	}
	if err != nil {
		return err
	}
	return s.MediaMarkUploaded(ctx, MediaMarkUploadedParams{UploadID: v.UploadID, MediaID: value(v.MediaID)})
}
