// Package fetch sends the HTTP side of an http case.
package fetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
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
		return Response{Err: errors.New("invalid HTTP request")}
	}
	for k, v := range req.Headers {
		r.Header.Set(k, v)
	}

	client := &http.Client{
		Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	res, err := client.Do(r)
	if err != nil {
		// net/http errors embed the complete URL, including query credentials.
		if errors.Is(err, context.DeadlineExceeded) {
			return Response{Err: errors.New("HTTP request timed out")}
		}
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			return Response{Err: errors.New("HTTP request timed out")}
		}
		return Response{Err: errors.New("HTTP request failed")}
	}
	defer res.Body.Close()

	data, err := io.ReadAll(io.LimitReader(res.Body, MaxBody+1))
	if err != nil {
		return Response{Status: res.StatusCode, Header: res.Header, Err: errors.New("HTTP response read failed")}
	}
	if len(data) > MaxBody {
		return Response{Status: res.StatusCode, Header: res.Header, Err: fmt.Errorf("HTTP response exceeds %d-byte limit", MaxBody)}
	}
	return Response{Status: res.StatusCode, Header: res.Header, Body: data}
}
