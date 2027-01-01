package contracttest

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// Inject the error after PostgreSQL commits, but before database/sql reports
// the result. A separate connection witnesses adoption of this specific key.
// Leave unrelated transactions (including the S3 intent) alone.
type lostAck struct {
	driver.Driver
	dsn       string
	committed func() bool
	dropped   atomic.Bool
}

type connector struct{ d *lostAck }

func (c connector) Driver() driver.Driver { return c.d.Driver }
func (c connector) Connect(context.Context) (driver.Conn, error) {
	conn, err := c.d.Open(c.d.dsn)
	if err != nil {
		return nil, err
	}
	return intercepted{conn, c.d}, nil
}

type intercepted struct {
	driver.Conn
	d *lostAck
}

func (c intercepted) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	// Preserve the host's isolation level, including Cloud's serializable writes.
	tx, err := c.Conn.(driver.ConnBeginTx).BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return ambiguous{tx, c.d}, nil
}

type ambiguous struct {
	driver.Tx
	d *lostAck
}

func (a ambiguous) Commit() error {
	if err := a.Tx.Commit(); err != nil {
		return err
	}
	if !a.d.dropped.Load() && a.d.committed() && a.d.dropped.CompareAndSwap(false, true) {
		return io.ErrUnexpectedEOF
	}
	return nil
}

// ImageCommit runs on an isolated, single-owner test server and real test S3.
func ImageCommit(t *testing.T, h http.Handler, handle **sql.DB, dsn, shop string, auth map[string]string, cleanup func() error) {
	t.Helper()
	db := *handle
	call := func(method, path string, data []byte, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, bytes.NewReader(data))
		for k, v := range auth {
			r.Header.Set(k, v)
		}
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("Content-Type", "image/png")
			r.Header.Set("X-Upload-Token", token)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}
	post := func(path string, data obj) obj {
		raw, _ := json.Marshal(data)
		rec := call("POST", path, raw, "")
		var v obj
		if rec.Code != 201 || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
			t.Fatal("commit fixture", path, rec.Code)
		}
		return v
	}
	base := "/v1/shops/" + shop + "/products"
	product := post(base, obj{"title": "Commit recovery", "price_irr": 20000, "stock_available": 1, "status": "draft"})["product"].(obj)["id"].(string)
	base += "/" + product
	ticket := post(base+"/image-uploads", nil)
	uid := ticket["upload_id"].(string)
	token := ticket["headers"].(obj)["X-Upload-Token"].(string)
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 9, 7))); err != nil {
		t.Fatal(err)
	}
	put := func() int { return call("PUT", ticket["upload_url"].(string), buf.Bytes(), token).Code }
	d := &lostAck{Driver: db.Driver(), dsn: dsn, committed: func() bool {
		var adopted bool
		return db.QueryRow("SELECT status='uploaded' AND media_object_id IS NOT NULL FROM media_uploads WHERE id=$1", uid).Scan(&adopted) == nil && adopted
	}}
	func() {
		pool := sql.OpenDB(connector{d})
		defer pool.Close()
		*handle = pool
		defer func() { *handle = db }()
		if code := put(); code < 500 || !d.dropped.Load() {
			t.Fatal("commit not intercepted", code, d.dropped.Load())
		}
	}()
	if code := put(); code != 401 && code != 403 {
		t.Fatal("upload reused", code)
	}
	img := post(base+"/images", obj{"upload_id": uid})
	if err := cleanup(); err != nil {
		t.Fatal(err)
	}
	read := call("GET", img["url"].(string), nil, "")
	var count int
	var size int64
	if err := db.QueryRow(`SELECT count(*),coalesce(sum(size_bytes),0) FROM media_objects WHERE shop_id=(SELECT shop_id FROM media_uploads WHERE id=$1) AND purpose='product'`, uid).Scan(&count, &size); err != nil || count != 1 || size <= 0 || read.Code != 200 || int64(read.Body.Len()) != size || img["size_bytes"] != float64(size) {
		t.Fatal("committed file", err, count, size, read.Code, read.Body.Len())
	}
	t.Log("dropped PUT commit acknowledgement, replay rejected, one readable object after cleanup", size)
}
