package casefile

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
