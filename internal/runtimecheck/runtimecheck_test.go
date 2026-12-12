package runtimecheck

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRuntimeCheckDetectsWrongOrChangedService(t *testing.T) {
	body := "expected"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) }))
	defer server.Close()
	sum := sha256.Sum256([]byte(body))
	path := filepath.Join(t.TempDir(), "contract.json")
	encoded, _ := json.Marshal(Contract{Version: 1, Probes: []Probe{{ID: "ui", URL: server.URL, SHA256: hex.EncodeToString(sum[:])}}})
	if err := os.WriteFile(path, encoded, 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil || c.Verify() != nil {
		t.Fatalf("matching service: %v", err)
	}
	body = "unrelated application"
	if err := c.Verify(); err == nil {
		t.Fatal("wrong service matched")
	}
	body = "expected"
	if err := os.WriteFile(path, append(encoded, ' '), 0600); err != nil {
		t.Fatal(err)
	}
	if err := c.Verify(); err == nil {
		t.Fatal("changed contract matched")
	}
}
func TestRejectsUnsafeOrEmptyContracts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.json")
	for _, s := range []string{`{"version":1,"probes":[]}`, `{"version":1,"probes":[{"id":"x","url":"http://example.com/","sha256":"` + strings.Repeat("0", 64) + `"}]}`, `{"version":1,"probes":[{"id":"x","url":"http://127.0.0.1/?token=x","sha256":"` + strings.Repeat("0", 64) + `"}]}`} {
		if err := os.WriteFile(path, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Fatal("unsafe contract accepted")
		}
	}
}
