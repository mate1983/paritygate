package fetch

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mate1983/paritygate/internal/casefile"
)

func TestOversizedResponseFailsInsteadOfTruncating(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprint(MaxBody+1))
		_, _ = w.Write(bytes.Repeat([]byte("x"), MaxBody+1))
	}))
	defer server.Close()
	result := Do(casefile.HTTPRequest{URL: server.URL}, 10*time.Second)
	if result.Err == nil {
		t.Fatalf("oversized response returned %d bytes without error", len(result.Body))
	}
}

func TestRedirectIsComparedRatherThanFollowed(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/final", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()
	result := Do(casefile.HTTPRequest{URL: server.URL + "/redirect"}, time.Second)
	if result.Err != nil || result.Status != http.StatusFound {
		t.Fatalf("redirect response: status=%d err=%v", result.Status, result.Err)
	}
}

func TestRequestErrorDoesNotIncludeURLCredentials(t *testing.T) {
	result := Do(casefile.HTTPRequest{URL: "http://127.0.0.1:1/path?token=private-canary"}, time.Second)
	if result.Err == nil || strings.Contains(result.Err.Error(), "private-canary") {
		t.Fatalf("request error should not disclose the URL: %v", result.Err)
	}
}
