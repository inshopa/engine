package host

import (
	"context"
	"encoding/base64"
	"errors"
	"time"

	"inshopa.ir/engine/objectstore"
)

type Storage struct{ Endpoint, Bucket, Region, AccessKey, SecretKey string }
type objects struct {
	client *objectstore.S3
	bucket string
}

func newObjects(c Storage) (*objects, error) {
	client, err := objectstore.NewS3(objectstore.Config{S3Endpoint: c.Endpoint, S3Region: c.Region, S3AccessKey: c.AccessKey, S3SecretKey: c.SecretKey, S3PathStyle: true})
	if err != nil {
		return nil, err
	}
	return &objects{client, c.Bucket}, nil
}

func InitBucket(ctx context.Context, c Storage) error {
	o, e := newObjects(c)
	if e != nil {
		return e
	}
	defer o.client.Close()
	return o.client.EnsureBucket(ctx, o.bucket)
}

func (r *request) catalog(action string) (any, error) {
	ctx := r.Context()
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
		key := id()
		_, e = o.client.PutUpload(ctx, o.bucket, r.shop+"/"+key, data)
		if errors.Is(e, objectstore.ErrIntegrity) {
			return nil, invalid
		}
		if e != nil {
			return nil, e
		}
		// Never publish the key until the upload has been admitted.
		var scope string
		err := r.atomic(func() error {
			if err := r.tx.QueryRowContext(ctx, "SELECT commerce_id FROM shops WHERE id=$1", r.shop).Scan(&scope); err != nil {
				return err
			}
			if err := r.reserveSpace(ctx, scope, int64(len(data))); err != nil {
				return err
			}
			return r.exec("INSERT INTO sdk_uploads(shop_id,object_key,size_bytes) VALUES($1,$2,$3)", scope, key, len(data))
		})
		if err != nil {
			check, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			var kept bool
			if e := r.DB.QueryRowContext(check, "SELECT EXISTS(SELECT FROM sdk_uploads WHERE shop_id=shop_uuid($1) AND object_key=$2)", r.shop, key).Scan(&kept); e == nil && !kept {
				_ = o.client.Delete(check, o.bucket, r.shop+"/"+key)
			}
			return nil, err
		}
		return object{"key": key}, nil
	}
	if !identifier.MatchString(in.Key) {
		return nil, invalid
	}
	data, typ, e := o.client.ReadUpload(ctx, o.bucket, r.shop+"/"+in.Key)
	return object{"data": data, "type": typ}, e
}

const storageUsage = `(SELECT coalesce(sum(size_bytes),0) FROM media_objects WHERE shop_id=$1)+(SELECT coalesce(sum(size_bytes),0) FROM sdk_uploads WHERE shop_id=$1)`

// Serialize both token and SDK uploads by shop. Use a fresh statement
// after the lock so the committed size includes concurrent uploads.
func (r *request) reserveSpace(ctx context.Context, shop string, size int64) error {
	var owner string
	if err := r.tx.QueryRowContext(ctx, "SELECT id FROM shops WHERE commerce_id=$1 FOR UPDATE", shop).Scan(&owner); err != nil {
		return err
	}
	cfg, ok := r.Config.Shops[owner]
	if !ok {
		return unauthorized
	}
	if max := cfg.Limits.Storage; max > 0 {
		var used int64
		if err := r.tx.QueryRowContext(ctx, "SELECT "+storageUsage, shop).Scan(&used); err != nil {
			return err
		}
		if size > max-used {
			return conflict
		}
	}
	return nil
}
