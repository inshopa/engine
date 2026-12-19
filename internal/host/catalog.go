package host

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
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

type variant struct {
	ID, Title    string
	Price, Stock int64
}
type product struct {
	ID, Title string
	Published bool
	Media     []string
	Variants  []variant
}

type publicCatalog struct {
	r       *request
	details map[string]object
}

func (store publicCatalog) ListPublicProducts(ctx context.Context, in catalog.ListPublicProductsInput) ([]catalog.ListPublicProductsRecord, error) {
	rows, err := store.r.DB.QueryContext(ctx, `SELECT p.id,p.shop,p.title,p.media,min(v.price),min(v.price)<>max(v.price),
 jsonb_agg(jsonb_build_object('id',v.id,'title',v.title,'price',v.price,'available',v.stock-v.reserved) ORDER BY v.id)
 FROM engine.products p JOIN engine.variants v ON (v.shop,v.product)=(p.shop,p.id)
 WHERE p.shop=$1 AND p.published GROUP BY p.shop,p.id ORDER BY p.id LIMIT $2 OFFSET $3`, in.ShopID, in.PageLimit, in.PageOffset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var values []catalog.ListPublicProductsRecord
	for rows.Next() {
		x := catalog.ListPublicProductsRecord{Status: "published"}
		var media, variants []byte
		if err = rows.Scan(&x.ID, &x.ShopID, &x.Title, &media, &x.DisplayPriceIrr, &x.PriceVaries, &variants); err != nil {
			return nil, err
		}
		values = append(values, x)
		store.details[x.ID] = object{"media": json.RawMessage(media), "variants": json.RawMessage(variants)}
	}
	return values, rows.Err()
}
func (r *request) catalog(action string) (any, error) {
	ctx := r.Context()
	if action == "products" {
		store := publicCatalog{r, map[string]object{}}
		items, _, err := catalog.Public(ctx, store, catalog.ListPublicProductsInput{ShopID: r.shop, PageLimit: 2147483647})
		if err != nil {
			return nil, err
		}
		out := make([]object, 0, len(items))
		for _, item := range items {
			row := store.details[item.ID]
			row["id"], row["title"], row["price"], row["priceVaries"] = item.ID, item.Title, item.DisplayPriceIRR, item.PriceVaries
			out = append(out, row)
		}
		return out, nil
	}
	if action == "product" {
		var p product
		if r.read(&p) != nil || !identifier.MatchString(p.ID) || strings.TrimSpace(p.Title) == "" || len(p.Variants) == 0 {
			return nil, invalid
		}
		if p.Media == nil {
			p.Media = []string{}
		}
		for _, key := range p.Media {
			if !identifier.MatchString(key) {
				return nil, invalid
			}
		}
		m, _ := json.Marshal(p.Media)
		e := r.atomic(func() error {
			if err := r.exec(`INSERT INTO engine.products VALUES ($1,$2,$3,$4,$5)
 ON CONFLICT(shop,id) DO UPDATE SET title=excluded.title,published=excluded.published,media=excluded.media`, r.shop, p.ID, p.Title, p.Published, string(m)); err != nil {
				return err
			}
			for _, v := range p.Variants {
				if !identifier.MatchString(v.ID) || v.Price <= 0 || v.Price > 1e12 || v.Stock < 0 {
					return invalid
				}
				if err := r.exec(`INSERT INTO engine.variants(shop,id,product,title,price,stock) VALUES($1,$2,$3,$4,$5,$6)
 ON CONFLICT(shop,id) DO UPDATE SET title=excluded.title,price=excluded.price,stock=excluded.stock
 WHERE engine.variants.product=excluded.product AND engine.variants.reserved<=excluded.stock`, r.shop, v.ID, p.ID, v.Title, v.Price, v.Stock); err != nil {
					return err
				}
			}
			return nil
		})
		return object{"id": p.ID}, e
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
