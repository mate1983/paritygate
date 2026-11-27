package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "parity.yaml"), `version: 1
units:
  - id: pass
    cases: cases/pass.jsonl
  - id: diff
    deps: [pass]
    cases: cases/diff.jsonl
`)
	writeFile(t, filepath.Join(dir, "cases/pass.jsonl"),
		`{"id":"ok","baseline":{"argv":["sh","-c","printf ok"]},"candidate":{"argv":["sh","-c","printf ok"]}}`)
	writeFile(t, filepath.Join(dir, "cases/diff.jsonl"),
		`{"id":"no","baseline":{"argv":["sh","-c","printf ok"]},"candidate":{"argv":["sh","-c","printf no"]}}`)
	return dir
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type toolResult struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	StructuredContent json.RawMessage `json:"structuredContent"`
	IsError           bool            `json:"isError"`
}

func decodeResponses(t *testing.T, out string) []rpcResponse {
	t.Helper()
	var resps []rpcResponse
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line == "" {
			continue
		}
		var r rpcResponse
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("response %q: %v", line, err)
		}
		resps = append(resps, r)
	}
	return resps
}

func TestServe(t *testing.T) {
	dir := newProject(t)
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"units","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"gate","arguments":{"units":["pass"]}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"compare","arguments":{"unit":"diff","case":"no"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"compare","arguments":{"unit":"diff","case":"missing"}}}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	if err := Serve(context.Background(), dir, "parity.yaml", strings.NewReader(input), &out); err != nil {
		t.Fatal(err)
	}
	resps := decodeResponses(t, out.String())
	if len(resps) != 6 {
		t.Fatalf("responses = %d, want 6", len(resps))
	}

	var init struct {
		ProtocolVersion string `json:"protocolVersion"`
		ServerInfo      struct {
			Name string `json:"name"`
		} `json:"serverInfo"`
	}
	if err := json.Unmarshal(resps[0].Result, &init); err != nil {
		t.Fatal(err)
	}
	if init.ProtocolVersion != "2025-06-18" || init.ServerInfo.Name != "paritygate" {
		t.Fatalf("initialize = %+v", init)
	}

	var list struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(resps[1].Result, &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Tools) != 3 {
		t.Fatalf("tools = %+v", list.Tools)
	}

	var unitsResult toolResult
	if err := json.Unmarshal(resps[2].Result, &unitsResult); err != nil {
		t.Fatal(err)
	}
	if text := unitsResult.Content[0].Text; !strings.Contains(text, `"pass"`) || !strings.Contains(text, `"diff"`) {
		t.Fatalf("units text = %s", text)
	}

	var gateResult toolResult
	if err := json.Unmarshal(resps[3].Result, &gateResult); err != nil {
		t.Fatal(err)
	}
	var gateReport struct {
		Exit  int `json:"exit"`
		Units []struct {
			Status string `json:"status"`
		} `json:"units"`
	}
	if err := json.Unmarshal(gateResult.StructuredContent, &gateReport); err != nil {
		t.Fatal(err)
	}
	if gateReport.Exit != 0 || gateResult.IsError {
		t.Fatalf("gate = %+v isError=%v", gateReport, gateResult.IsError)
	}

	var compareResult toolResult
	if err := json.Unmarshal(resps[4].Result, &compareResult); err != nil {
		t.Fatal(err)
	}
	var compareReport struct {
		Exit  int `json:"exit"`
		Units []struct {
			Cases []struct {
				ID string `json:"id"`
			} `json:"cases"`
		} `json:"units"`
	}
	if err := json.Unmarshal(compareResult.StructuredContent, &compareReport); err != nil {
		t.Fatal(err)
	}
	if compareReport.Exit != 1 || len(compareReport.Units[0].Cases) != 1 || compareReport.Units[0].Cases[0].ID != "no" {
		t.Fatalf("compare = %+v", compareReport)
	}

	if resps[5].Error == nil || resps[5].Error.Code != -32602 {
		t.Fatalf("missing case error = %+v", resps[5].Error)
	}

	if _, err := os.Stat(filepath.Join(dir, ".parity")); !os.IsNotExist(err) {
		t.Fatalf("MCP wrote project state: %v", err)
	}
}

func TestUnknownMethod(t *testing.T) {
	var out bytes.Buffer
	input := `{"jsonrpc":"2.0","id":1,"method":"nope"}` + "\n"
	if err := Serve(context.Background(), t.TempDir(), "parity.yaml", strings.NewReader(input), &out); err != nil {
		t.Fatal(err)
	}
	resps := decodeResponses(t, out.String())
	if len(resps) != 1 || resps[0].Error == nil || resps[0].Error.Code != -32601 {
		t.Fatalf("responses = %+v", resps)
	}
}
