// Package fetch sends the HTTP side of an http case.
package fetch

import (
	"context"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/mate1983/paritygate/internal/casefile"
)

// MaxBody caps how much of a response body is read.
const MaxBody = 32 << 20

// Response is the captured outcome of one request. A non-2xx status is data,
// not an error.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
	Err    error
}

// Do sends req. The caller owns the timeout.
func Do(req casefile.HTTPRequest, timeout time.Duration) Response {
	method := req.Method
	if method == "" {
		method = http.MethodGet
	}

	ctx := context.Background()
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	var body io.Reader
	if req.Body != "" {
		body = strings.NewReader(req.Body)
	}
	r, err := http.NewRequestWithContext(ctx, method, req.URL, body)
	if err != nil {
		return Response{Err: err}
	}
	for k, v := range req.Headers {
		r.Header.Set(k, v)
	}

	client := &http.Client{Timeout: timeout}
	res, err := client.Do(r)
	if err != nil {
		return Response{Err: err}
	}
	defer res.Body.Close()

	data, err := io.ReadAll(io.LimitReader(res.Body, MaxBody))
	if err != nil {
		return Response{Status: res.StatusCode, Header: res.Header, Err: err}
	}
	return Response{Status: res.StatusCode, Header: res.Header, Body: data}
}
