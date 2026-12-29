package host

import (
	"bytes"
	"context"
	"encoding/base64"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"inshopa.ir/engine/commercepg"
	"inshopa.ir/engine/core/catalog"
	"io"
	"net/http"
	"strings"
)

type Storage struct{ Endpoint, Bucket, Region, AccessKey, SecretKey string }
type objects struct {
	client *s3.Client
	bucket string
}

func newObjects(c Storage) *objects {
	return &objects{s3.New(s3.Options{Region: c.Region, BaseEndpoint: aws.String(c.Endpoint), UsePathStyle: true, Credentials: credentials.NewStaticCredentialsProvider(c.AccessKey, c.SecretKey, "")}), c.Bucket}
}
func InitBucket(ctx context.Context, c Storage) error {
	o := newObjects(c)
	if _, e := o.client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: &o.bucket}); e == nil {
		return nil
	}
	_, e := o.client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: &o.bucket})
	return e
}

func (r *request) catalog(action string) (any, error) {
	ctx := r.Context()
	if action == "products" {
		var shop string
		if e := r.DB.QueryRowContext(ctx, "SELECT commerce_id FROM shops WHERE id=$1", r.shop).Scan(&shop); e != nil {
			return nil, e
		}
		store := commercepg.New(r.DB)
		items, _, e := catalog.Public(ctx, store, catalog.ListPublicProductsInput{ShopID: shop, PageLimit: 2147483647})
		if e != nil {
			return nil, e
		}
		out := make([]object, 0, len(items))
		for _, item := range items {
			variants, e := catalog.Variants(ctx, store, shop, item.ID, true)
			if e != nil {
				return nil, e
			}
			images, e := r.images(ctx, shop, item.ID)
			if e != nil {
				return nil, e
			}
			media := make([]string, 0, len(images))
			for _, im := range images {
				media = append(media, r.Config.PublicURL+im.URL)
			}
			values := make([]object, 0, len(variants))
			for _, v := range variants {
				labels := []string{}
				for _, opt := range v.OptionValues {
					labels = append(labels, opt.ValueLabel)
				}
				values = append(values, object{"id": v.ID, "price": v.PriceIRR, "available": v.StockAvailable, "title": strings.Join(labels, " / ")})
			}
			out = append(out, object{"id": item.ID, "title": item.Title, "price": item.DisplayPriceIRR, "priceVaries": item.PriceVaries, "media": media, "variants": values})
		}
		return out, nil
	}
	var in struct{ Key, Data string }
	if r.storage == nil || r.read(&in) != nil {
		return nil, invalid
	}
	o := r.storage
	if action == "upload" {
		data, e := base64.StdEncoding.DecodeString(in.Data)
		if e != nil {
			return nil, invalid
		}
		typ := http.DetectContentType(data)
		switch typ {
		case "image/jpeg", "image/png", "image/webp":
		default:
			return nil, invalid
		}
		key := id()
		_, e = o.client.PutObject(ctx, &s3.PutObjectInput{Bucket: &o.bucket, Key: aws.String(r.shop + "/" + key), ContentType: &typ, Body: bytes.NewReader(data)})
		return object{"key": key}, e
	}
	if !identifier.MatchString(in.Key) {
		return nil, invalid
	}
	v, e := o.client.GetObject(ctx, &s3.GetObjectInput{Bucket: &o.bucket, Key: aws.String(r.shop + "/" + in.Key)})
	if e != nil {
		return nil, e
	}
	defer v.Body.Close()
	data, e := io.ReadAll(io.LimitReader(v.Body, 1<<20))
	return object{"data": data, "type": v.ContentType}, e
}
