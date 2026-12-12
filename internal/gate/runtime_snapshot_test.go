package gate

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/mate1983/paritygate/internal/casefile"
	"github.com/mate1983/paritygate/internal/manifest"
)

func TestValidatedCaseSnapshotRejectsAtomicReplacementBeforeExecution(t *testing.T) {
	root := t.TempDir()
	var calls atomic.Int32
	unbound := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte("same"))
	}))
	defer unbound.Close()
	path := filepath.Join(root, "cases.jsonl")
	oldCase := `{"id":"one","compare":"http","baseline":{"http":{"url":"http://127.0.0.1:1"}},"candidate":{"http":{"url":"http://127.0.0.1:1"}}}`
	newCase := fmt.Sprintf(`{"id":"one","compare":"http","baseline":{"http":{"url":%q}},"candidate":{"http":{"url":%q}}}`, unbound.URL, unbound.URL)
	if err := os.WriteFile(path, []byte(oldCase+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	_, digest, err := casefile.LoadWithDigest(root, "cases.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	replacement := filepath.Join(root, "replacement.jsonl")
	if err := os.WriteFile(replacement, []byte(newCase+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}
	summary := Run(root, []manifest.Unit{{ID: "sample", Cases: "cases.jsonl"}}, Options{
		NoEvidenceWrite: true, ValidatedCaseDigests: map[string]string{"sample": digest},
	})
	if summary.Exit != ExitBroken {
		t.Fatalf("swapped case returned %d", summary.Exit)
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("unbound service called %d times", got)
	}
}
