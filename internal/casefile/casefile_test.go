package casefile

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadWithDigestHashesTheParsedBytes(t *testing.T) {
	dir := t.TempDir()
	body := "# synthetic case\r\n" + `{"id":"one","baseline":{"argv":["true"]},"candidate":{"argv":["true"]}}` + "\r\n"
	writeCaseFile(t, dir, body)
	cases, got, err := LoadWithDigest(dir, "cases.jsonl")
	if err != nil || len(cases) != 1 || cases[0].ID != "one" {
		t.Fatalf("cases=%v err=%v", cases, err)
	}
	sum := sha256.Sum256([]byte(body))
	if got != hex.EncodeToString(sum[:]) {
		t.Fatalf("digest %s did not cover the parsed bytes", got)
	}
}

func writeCaseFile(t *testing.T, dir, body string) string {
	t.Helper()
	path := filepath.Join(dir, "cases.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadModesAndStdin(t *testing.T) {
	dir := t.TempDir()
	writeCaseFile(t, dir, `
# http case
{"id":"list","compare":"http","baseline":{"http":{"method":"GET","url":"http://127.0.0.1:8081/api"}},"candidate":{"http":{"url":"http://127.0.0.1:8082/api"}},"compare_headers":["content-type"],"ignore_paths":["$.data.serverTime"],"sort_arrays":true}
{"id":"hex","compare":"frame","stdin_hex":"01 02:03","baseline":{"argv":["sh","-c","cat"]},"candidate":{"argv":["sh","-c","cat"]}}
{"id":"b64","compare":"json","stdin_base64":"AQID","baseline":{"argv":["sh","-c","cat"]},"candidate":{"argv":["sh","-c","cat"]}}
`)
	cases, err := Load(dir, "cases.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 3 {
		t.Fatalf("cases = %d, want 3", len(cases))
	}
	if cases[0].Mode() != ModeHTTP || cases[0].CompareHeaders[0] != "content-type" {
		t.Fatalf("http case = %+v", cases[0])
	}
	for _, c := range cases[1:] {
		data, err := c.StdinBytes(dir)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(data, []byte{1, 2, 3}) {
			t.Fatalf("case %s stdin = %v, want 01 02 03", c.ID, data)
		}
	}
}

func TestTimeoutCannotOverflowDuration(t *testing.T) {
	dir := t.TempDir()
	writeCaseFile(t, dir, `{"id":"overflow","timeout_ms":9223372036855,"baseline":{"argv":["true"]},"candidate":{"argv":["true"]}}`)
	if _, err := Load(dir, "cases.jsonl"); err == nil {
		t.Fatal("overflowing timeout was accepted")
	}
}

func TestStdinFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "frame.bin"), []byte{0xde, 0xad}, 0o644); err != nil {
		t.Fatal(err)
	}
	c := Case{StdinFile: "frame.bin"}
	data, err := c.StdinBytes(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, []byte{0xde, 0xad}) {
		t.Fatalf("stdin = %v", data)
	}
}

func TestStdinFileRejectsOversizedAndNonRegularInputs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "large.bin")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(MaxStdin + 1); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"large.bin", os.DevNull} {
		if _, err := (Case{StdinFile: name}).StdinBytes(dir); err == nil {
			t.Fatalf("unsafe stdin file %q was accepted", name)
		}
	}
}

func TestInvalidCases(t *testing.T) {
	tests := []struct {
		name string
		line string
		want string
	}{
		{
			name: "two stdin sources",
			line: `{"id":"x","stdin":"a","stdin_hex":"00","baseline":{"argv":["cat"]},"candidate":{"argv":["cat"]}}`,
			want: "set only one",
		},
		{
			name: "http with argv",
			line: `{"id":"x","compare":"http","baseline":{"argv":["cat"],"http":{"url":"http://a"}},"candidate":{"http":{"url":"http://b"}}}`,
			want: "does not take argv",
		},
		{
			name: "http bad scheme",
			line: `{"id":"x","compare":"http","baseline":{"http":{"url":"ftp://a"}},"candidate":{"http":{"url":"http://b"}}}`,
			want: "scheme",
		},
		{
			name: "unknown mode",
			line: `{"id":"x","compare":"sql","baseline":{"argv":["cat"]},"candidate":{"argv":["cat"]}}`,
			want: "unknown compare mode",
		},
		{
			name: "http request without mode",
			line: `{"id":"x","baseline":{"argv":["cat"],"http":{"url":"http://a"}},"candidate":{"argv":["cat"]}}`,
			want: "without compare: http",
		},
		{
			name: "unknown comparison option",
			line: `{"id":"x","sort_array":true,"baseline":{"argv":["cat"]},"candidate":{"argv":["cat"]}}`,
			want: "unknown field",
		},
		{
			name: "unsafe case id",
			line: `{"id":"x|other","baseline":{"argv":["cat"]},"candidate":{"argv":["cat"]}}`,
			want: "case id",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeCaseFile(t, dir, tc.line)
			_, err := Load(dir, "cases.jsonl")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}
