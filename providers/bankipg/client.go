// Package bankipg implements bank protocols for shop checkout.
package bankipg

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Client struct{ Transport http.RoundTripper }
type Payment struct {
	OrderID, Amount int64
	Callback        string
}

var errResponse = errors.New("unexpected bank response")
var ErrRejected = errors.New("bank rejected payment request")

func (c Client) post(ctx context.Context, endpoint, contentType, action string, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", contentType)
	if action != "" {
		req.Header.Set("SOAPAction", strconv.Quote(action))
	}
	return c.send(req)
}

func (c Client) send(req *http.Request) ([]byte, error) {
	client := http.Client{Timeout: 12 * time.Second, Transport: c.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("bank request unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errResponse
	}
	const limit = 64 << 10
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) > limit {
		return nil, errResponse
	}
	return data, nil
}

func RedirectURL(provider, token string) string {
	switch provider {
	case "parsian":
		n, err := strconv.ParseInt(token, 10, 64)
		if err == nil && n > 0 && strconv.FormatInt(n, 10) == token {
			return "https://pec.shaparak.ir/NewIPG/?token=" + token
		}
	case "sadad":
		if len(token) > 0 && len(token) <= 512 && strings.IndexFunc(token, func(r rune) bool { return r < 33 || r > 126 }) < 0 {
			return "https://sadad.shaparak.ir/Purchase?Token=" + url.QueryEscape(token)
		}
	}
	return ""
}
