package host

import (
	"context"
	"encoding/base64"
	"errors"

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
		return object{"key": key}, e
	}
	if !identifier.MatchString(in.Key) {
		return nil, invalid
	}
	data, typ, e := o.client.ReadUpload(ctx, o.bucket, r.shop+"/"+in.Key)
	return object{"data": data, "type": typ}, e
}
