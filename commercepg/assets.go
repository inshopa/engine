package commercepg

import (
	"context"
	"database/sql"
	"inshopa.ir/engine/commercepg/internal/dbquery"
	"inshopa.ir/engine/core/inventory"
	"time"
)

type MediaReadUploadCapacityParams struct {
	ShopID    string
	ProductID string
}
type MediaReadUploadCapacityRow struct {
	ImageCount int64
	UsedBytes  string
}

func (s Store) MediaReadUploadCapacity(ctx context.Context, arg MediaReadUploadCapacityParams) (MediaReadUploadCapacityRow, error) {
	v, err := s.q.MediaReadUploadCapacity(ctx, dbquery.MediaReadUploadCapacityParams(arg))
	return MediaReadUploadCapacityRow(v), err
}

type MediaCreateUploadParams struct {
	UploadID  string
	ShopID    string
	ProductID string
	TokenHash string
	ExpiresAt time.Time
}

func (s Store) MediaCreateUpload(ctx context.Context, arg MediaCreateUploadParams) error {
	return s.q.MediaCreateUpload(ctx, dbquery.MediaCreateUploadParams(arg))
}

type MediaReadUploadParams struct {
	UploadID string
}
type MediaReadUploadRow struct {
	ShopID    string
	ProductID string
	TokenHash string
	Status    string
	ExpiresAt time.Time
}

func (s Store) MediaReadUpload(ctx context.Context, arg MediaReadUploadParams) (MediaReadUploadRow, error) {
	v, err := s.q.MediaReadUpload(ctx, dbquery.MediaReadUploadParams(arg))
	return MediaReadUploadRow(v), err
}

type MediaLockUploadParams struct {
	UploadID string
}
type MediaLockUploadRow struct {
	Status    string
	ExpiresAt time.Time
}

func (s Store) MediaLockUpload(ctx context.Context, arg MediaLockUploadParams) (MediaLockUploadRow, error) {
	v, err := s.q.MediaLockUpload(ctx, dbquery.MediaLockUploadParams(arg))
	return MediaLockUploadRow(v), err
}

type MediaReadUsedBytesParams struct {
	ShopID string
}

func (s Store) MediaReadUsedBytes(ctx context.Context, arg MediaReadUsedBytesParams) (string, error) {
	return s.q.MediaReadUsedBytes(ctx, dbquery.MediaReadUsedBytesParams(arg))
}

type MediaCreateS3ObjectParams struct {
	MediaID   string
	ShopID    string
	Bucket    sql.NullString
	ObjectKey sql.NullString
	Sha256    sql.NullString
	SizeBytes int64
	Width     int32
	Height    int32
}

func (s Store) MediaCreateS3Object(ctx context.Context, arg MediaCreateS3ObjectParams) error {
	return s.q.MediaCreateS3Object(ctx, dbquery.MediaCreateS3ObjectParams(arg))
}

type MediaMarkUploadedParams struct {
	MediaID  sql.NullString
	UploadID string
}

func (s Store) MediaMarkUploaded(ctx context.Context, arg MediaMarkUploadedParams) error {
	return s.q.MediaMarkUploaded(ctx, dbquery.MediaMarkUploadedParams(arg))
}

type MediaLockAttachUploadParams struct {
	UploadID  string
	ShopID    string
	ProductID string
}
type MediaLockAttachUploadRow struct {
	Status        string
	MediaObjectID sql.NullString
	ExpiresAt     time.Time
}

func (s Store) MediaLockAttachUpload(ctx context.Context, arg MediaLockAttachUploadParams) (MediaLockAttachUploadRow, error) {
	v, err := s.q.MediaLockAttachUpload(ctx, dbquery.MediaLockAttachUploadParams(arg))
	return MediaLockAttachUploadRow(v), err
}

type MediaGetAttachedImageParams struct {
	MediaID sql.NullString
}
type MediaGetAttachedImageRow struct {
	PID       string
	Position  int32
	Width     int32
	Height    int32
	SizeBytes int64
}

func (s Store) MediaGetAttachedImage(ctx context.Context, arg MediaGetAttachedImageParams) (MediaGetAttachedImageRow, error) {
	v, err := s.q.MediaGetAttachedImage(ctx, dbquery.MediaGetAttachedImageParams(arg))
	return MediaGetAttachedImageRow(v), err
}

type MediaReadImagePositionParams struct {
	ShopID    string
	ProductID string
}
type MediaReadImagePositionRow struct {
	ImageCount int64
	Position   int32
}

func (s Store) MediaReadImagePosition(ctx context.Context, arg MediaReadImagePositionParams) (MediaReadImagePositionRow, error) {
	v, err := s.q.MediaReadImagePosition(ctx, dbquery.MediaReadImagePositionParams(arg))
	return MediaReadImagePositionRow(v), err
}

type MediaAttachImageParams struct {
	ImageID   string
	ShopID    string
	ProductID string
	MediaID   string
	Position  int32
}

func (s Store) MediaAttachImage(ctx context.Context, arg MediaAttachImageParams) error {
	return s.q.MediaAttachImage(ctx, dbquery.MediaAttachImageParams(arg))
}

type MediaMarkAttachedParams struct {
	UploadID string
}

func (s Store) MediaMarkAttached(ctx context.Context, arg MediaMarkAttachedParams) error {
	return s.q.MediaMarkAttached(ctx, dbquery.MediaMarkAttachedParams(arg))
}

type MediaReadDimensionsParams struct {
	MediaID string
}
type MediaReadDimensionsRow struct {
	Width     int32
	Height    int32
	SizeBytes int64
}

func (s Store) MediaReadDimensions(ctx context.Context, arg MediaReadDimensionsParams) (MediaReadDimensionsRow, error) {
	v, err := s.q.MediaReadDimensions(ctx, dbquery.MediaReadDimensionsParams(arg))
	return MediaReadDimensionsRow(v), err
}

type MediaDeleteImageParams struct {
	ShopID    string
	ProductID string
	ImageID   string
}

func (s Store) MediaDeleteImage(ctx context.Context, arg MediaDeleteImageParams) (string, error) {
	return s.q.MediaDeleteImage(ctx, dbquery.MediaDeleteImageParams(arg))
}

type MediaDeleteUploadsForObjectParams struct {
	MediaID sql.NullString
}

func (s Store) MediaDeleteUploadsForObject(ctx context.Context, arg MediaDeleteUploadsForObjectParams) error {
	return s.q.MediaDeleteUploadsForObject(ctx, dbquery.MediaDeleteUploadsForObjectParams(arg))
}

type MediaDeleteObjectParams struct {
	MediaID string
}

func (s Store) MediaDeleteObject(ctx context.Context, arg MediaDeleteObjectParams) error {
	return s.q.MediaDeleteObject(ctx, dbquery.MediaDeleteObjectParams(arg))
}

type MediaReadImageParams struct {
	ImageID string
}
type MediaReadImageRow struct {
	PShopID    string
	PProductID string
	Status     string
	Bytes      []byte
	Provider   string
	Bucket     sql.NullString
	ObjectKey  sql.NullString
	Sha256     sql.NullString
	SizeBytes  int64
}

func (s Store) MediaReadImage(ctx context.Context, arg MediaReadImageParams) (MediaReadImageRow, error) {
	v, err := s.q.MediaReadImage(ctx, dbquery.MediaReadImageParams(arg))
	return MediaReadImageRow(v), err
}

type StockAlertListParams struct {
	ShopID    string
	ProductID string
}
type StockAlertListRow struct {
	VariantID      string
	StockAvailable int64
	Threshold      sql.NullInt64
	Enabled        bool
}

func (s Store) StockAlertList(ctx context.Context, arg StockAlertListParams) ([]StockAlertListRow, error) {
	v, err := s.q.StockAlertList(ctx, dbquery.StockAlertListParams(arg))
	out := make([]StockAlertListRow, len(v))
	for i := range v {
		out[i] = StockAlertListRow(v[i])
	}
	return out, err
}

type StockAlertLockVariantParams struct {
	ShopID    string
	ProductID string
	ID        string
}

func (s Store) StockAlertLockVariant(ctx context.Context, arg StockAlertLockVariantParams) (string, error) {
	return s.q.StockAlertLockVariant(ctx, dbquery.StockAlertLockVariantParams(arg))
}

type StockAlertUpsertRuleParams struct {
	ShopID    string
	VariantID string
	Threshold int64
	Enabled   bool
}

func (s Store) StockAlertUpsertRule(ctx context.Context, arg StockAlertUpsertRuleParams) error {
	return s.q.StockAlertUpsertRule(ctx, dbquery.StockAlertUpsertRuleParams(arg))
}

type StockAlertUpdateEpisodeParams struct {
	ShopID    string
	VariantID string
	IsLow     bool
	Episode   int64
}

func (s Store) StockAlertUpdateEpisode(ctx context.Context, arg StockAlertUpdateEpisodeParams) error {
	return s.q.StockAlertUpdateEpisode(ctx, dbquery.StockAlertUpdateEpisodeParams(arg))
}

type StockAlertInsertEventParams struct {
	ID        string
	ShopID    string
	VariantID string
	Episode   int64
	Available int64
	Threshold int64
}

func (s Store) StockAlertInsertEvent(ctx context.Context, arg StockAlertInsertEventParams) (time.Time, error) {
	return s.q.StockAlertInsertEvent(ctx, dbquery.StockAlertInsertEventParams(arg))
}

type ListProductImagesParams struct {
	ShopID    string
	ProductID string
}
type ListProductImagesRow struct {
	ID        string
	Position  int32
	AltText   string
	Width     int32
	Height    int32
	SizeBytes int64
}

func (s Store) ListProductImages(ctx context.Context, arg ListProductImagesParams) ([]ListProductImagesRow, error) {
	v, err := s.q.ListProductImages(ctx, dbquery.ListProductImagesParams(arg))
	out := make([]ListProductImagesRow, len(v))
	for i := range v {
		out[i] = ListProductImagesRow(v[i])
	}
	return out, err
}

func (s Store) MoveCover(ctx context.Context, shop, product, image string) (int64, error) {
	return s.q.MoveCoverFirst(ctx, dbquery.MoveCoverFirstParams{ShopID: shop, ProductID: product, ImageID: image})
}
func (s Store) SetAlt(ctx context.Context, shop, product, image, alt, expected string) (int64, error) {
	return s.q.SetImageAlt(ctx, dbquery.SetImageAltParams{ShopID: shop, ProductID: product, ImageID: image, AltText: alt, Expected: expected})
}

func (s Store) AlertRules(ctx context.Context, shop, product string) ([]inventory.AlertRule, error) {
	rows, err := s.StockAlertList(ctx, StockAlertListParams{ShopID: shop, ProductID: product})
	rules := make([]inventory.AlertRule, 0, len(rows))
	for _, row := range rows {
		v := inventory.AlertRule{VariantID: row.VariantID, Available: row.StockAvailable, Enabled: row.Enabled}
		if row.Threshold.Valid {
			v.Threshold = &row.Threshold.Int64
		}
		rules = append(rules, v)
	}
	return rules, err
}

func (s Store) SetAlert(ctx context.Context, shop, product, variant string, threshold int64, enabled bool) error {
	id, err := s.StockAlertLockVariant(ctx, StockAlertLockVariantParams{ShopID: shop, ProductID: product, ID: variant})
	if err != nil {
		return missing(err)
	}
	return s.StockAlertUpsertRule(ctx, StockAlertUpsertRuleParams{ShopID: shop, VariantID: id, Threshold: threshold, Enabled: enabled})
}
