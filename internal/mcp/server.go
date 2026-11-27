// Package mcp serves a read-only Model Context Protocol server over stdio.
//
// The tools never write project files: no fingerprints, captures or reports.
// They do execute the configured commands, so treat them as an open-world
// capability and keep the candidate under test isolated.
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/mate1983/paritygate/internal/gate"
	"github.com/mate1983/paritygate/internal/manifest"
	"github.com/mate1983/paritygate/internal/version"
)

const latestProtocol = "2025-06-18"

var supportedProtocols = map[string]bool{
	"2024-11-05": true,
	"2025-03-26": true,
	"2025-06-18": true,
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type server struct {
	root   string
	config string
}

// Serve reads newline-delimited JSON-RPC from in and writes responses to out.
// It returns nil on EOF.
func Serve(ctx context.Context, root, config string, in io.Reader, out io.Writer) error {
	s := &server{root: root, config: config}
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	enc := json.NewEncoder(out)

	for sc.Scan() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var req request
		if err := json.Unmarshal(line, &req); err != nil {
			if err := enc.Encode(response{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{Code: -32700, Message: "parse error"}}); err != nil {
				return err
			}
			continue
		}
		if len(req.ID) == 0 || string(req.ID) == "null" {
			continue // notifications need no response
		}

		resp := response{JSONRPC: "2.0", ID: req.ID}
		result, rerr := s.handle(req)
		if rerr != nil {
			resp.Error = rerr
		} else {
			resp.Result = result
		}
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
	return sc.Err()
}

func (s *server) handle(req request) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &params)
		protocol := params.ProtocolVersion
		if !supportedProtocols[protocol] {
			protocol = latestProtocol
		}
		return map[string]any{
			"protocolVersion": protocol,
			"capabilities": map[string]any{
				"tools": map[string]any{"listChanged": false},
			},
			"serverInfo": map[string]any{"name": "paritygate", "version": version.Number},
			"instructions": "Read-only parity tools. units lists work in dependency order; " +
				"compare runs one unit and returns case diffs; gate runs units and returns exit 0/1/2. " +
				"These tools never write project files.",
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": toolDefs()}, nil
	case "tools/call":
		return s.callTool(req.Params)
	default:
		return nil, &rpcError{Code: -32601, Message: fmt.Sprintf("method %q not found", req.Method)}
	}
}

func toolDefs() []map[string]any {
	return []map[string]any{
		{
			"name":        "units",
			"description": "List parity units in dependency order with their case files.",
			"inputSchema": map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			"annotations": map[string]any{"openWorldHint": false},
		},
		{
			"name":        "compare",
			"description": "Run one unit (optionally one case) and return per-case diffs. Never writes project files.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"unit": map[string]any{"type": "string", "description": "unit id"},
					"case": map[string]any{"type": "string", "description": "case id; omit to compare every case"},
				},
				"required":             []string{"unit"},
				"additionalProperties": false,
			},
			"annotations": map[string]any{"openWorldHint": true},
		},
		{
			"name":        "gate",
			"description": "Gate units and return exit 0 (pass), 1 (mismatch) or 2 (broken). Never writes reports or evidence.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"units": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "unit ids; omit for every unit",
					},
				},
				"additionalProperties": false,
			},
			"annotations": map[string]any{"openWorldHint": true},
		},
	}
}

type callParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

type caseReport struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
	Diffs  any    `json:"diffs,omitempty"`
}

type unitReport struct {
	ID     string       `json:"id"`
	Title  string       `json:"title,omitempty"`
	Status string       `json:"status"`
	Cases  []caseReport `json:"cases"`
}

type gateReport struct {
	Exit    int            `json:"exit"`
	Units   []unitReport   `json:"units"`
	Summary map[string]int `json:"summary"`
}

func (s *server) callTool(raw json.RawMessage) (any, *rpcError) {
	var params callParams
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, &rpcError{Code: -32602, Message: "invalid params: " + err.Error()}
	}
	switch params.Name {
	case "units":
		return s.unitsTool()
	case "compare":
		return s.compareTool(params.Arguments)
	case "gate":
		return s.gateTool(params.Arguments)
	default:
		return nil, &rpcError{Code: -32602, Message: fmt.Sprintf("unknown tool %q", params.Name)}
	}
}

func (s *server) load() (*manifest.Manifest, *rpcError) {
	m, _, err := manifest.Load(s.root, s.config)
	if err != nil {
		return nil, &rpcError{Code: -32603, Message: err.Error()}
	}
	return m, nil
}

func (s *server) unitsTool() (any, *rpcError) {
	m, rerr := s.load()
	if rerr != nil {
		return nil, rerr
	}
	ordered, err := m.Select(nil)
	if err != nil {
		return nil, &rpcError{Code: -32603, Message: err.Error()}
	}
	return textResult(ordered, false), nil
}

func (s *server) compareTool(raw json.RawMessage) (any, *rpcError) {
	var args struct {
		Unit string `json:"unit"`
		Case string `json:"case"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, &rpcError{Code: -32602, Message: "invalid params: " + err.Error()}
	}
	if args.Unit == "" {
		return nil, &rpcError{Code: -32602, Message: "unit is required"}
	}
	selected, rerr := s.selectUnits([]string{args.Unit})
	if rerr != nil {
		return nil, rerr
	}
	sum := gate.Run(s.root, selected, gate.Options{NoEvidenceWrite: true})
	report := buildReport(sum)

	if args.Case != "" {
		found := false
		for i := range report.Units {
			cases := report.Units[i].Cases
			filtered := make([]caseReport, 0, 1)
			for _, c := range cases {
				if c.ID == args.Case {
					filtered = append(filtered, c)
					found = true
				}
			}
			report.Units[i].Cases = filtered
		}
		if !found {
			return nil, &rpcError{Code: -32602, Message: fmt.Sprintf("case %q not found in unit %q", args.Case, args.Unit)}
		}
		recompute(&report)
	}
	isError := reportHasErrors(report)
	return textResult(report, isError), nil
}

func (s *server) gateTool(raw json.RawMessage) (any, *rpcError) {
	var args struct {
		Units []string `json:"units"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &args); err != nil {
			return nil, &rpcError{Code: -32602, Message: "invalid params: " + err.Error()}
		}
	}
	selected, rerr := s.selectUnits(args.Units)
	if rerr != nil {
		return nil, rerr
	}
	sum := gate.Run(s.root, selected, gate.Options{NoEvidenceWrite: true})
	report := buildReport(sum)
	report.Exit = sum.Exit
	return textResult(report, sum.Exit == gate.ExitBroken), nil
}

func (s *server) selectUnits(ids []string) ([]manifest.Unit, *rpcError) {
	m, rerr := s.load()
	if rerr != nil {
		return nil, rerr
	}
	selected, err := m.Select(ids)
	if err != nil {
		return nil, &rpcError{Code: -32602, Message: err.Error()}
	}
	return selected, nil
}

func buildReport(sum gate.Summary) gateReport {
	report := gateReport{Exit: sum.Exit, Units: make([]unitReport, 0, len(sum.Units))}
	cases, matched, passed := sum.Totals()
	report.Summary = map[string]int{"cases": cases, "matched": matched, "unitsPassed": passed}
	for _, u := range sum.Units {
		ur := unitReport{ID: u.Unit.ID, Title: u.Unit.Title, Status: u.Status()}
		for _, c := range u.Cases {
			cr := caseReport{ID: c.Case.ID, Status: c.Status()}
			if c.Err != nil {
				cr.Error = c.Err.Error()
			}
			if len(c.Diffs) > 0 {
				cr.Diffs = c.Diffs
			}
			ur.Cases = append(ur.Cases, cr)
		}
		report.Units = append(report.Units, ur)
	}
	return report
}

func reportHasErrors(r gateReport) bool {
	for _, u := range r.Units {
		for _, c := range u.Cases {
			if c.Status == "ERROR" {
				return true
			}
		}
	}
	return false
}

// recompute refreshes status/exit/summary after filtering to a single case.
func recompute(r *gateReport) {
	r.Exit = 0
	cases, matched, passed := 0, 0, 0
	for i := range r.Units {
		u := &r.Units[i]
		worst := "PASS"
		for _, c := range u.Cases {
			cases++
			switch c.Status {
			case "ERROR":
				worst = "ERROR"
				r.Exit = 2
			case "DIFF":
				if worst != "ERROR" {
					worst = "DIFF"
				}
				if r.Exit < 2 {
					r.Exit = 1
				}
			default:
				matched++
			}
		}
		u.Status = worst
		if worst == "PASS" {
			passed++
		}
	}
	r.Summary = map[string]int{"cases": cases, "matched": matched, "unitsPassed": passed}
}

func textResult(v any, isError bool) map[string]any {
	text, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		text = []byte(fmt.Sprintf(`{"error":%q}`, err.Error()))
		isError = true
	}
	return map[string]any{
		"content":           []map[string]any{{"type": "text", "text": string(text)}},
		"structuredContent": v,
		"isError":           isError,
	}
}
