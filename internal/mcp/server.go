// Package mcp serves a Model Context Protocol server over stdio.
//
// The server does not write fingerprints, captures or reports. Configured
// commands and HTTP requests can have side effects; use an isolated environment.
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/mate1983/paritygate/internal/casefile"
	"github.com/mate1983/paritygate/internal/gate"
	"github.com/mate1983/paritygate/internal/ledger"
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
			"instructions": "units lists work in dependency order; " +
				"ledger lists mapping and unrun scope; compare runs a unit and prerequisites; gate returns exit 0/1/2. " +
				"The server does not write evidence or reports; configured commands and HTTP requests can have side effects.",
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
			"name":        "ledger",
			"description": "List source-to-target mappings and scope as an unrun inventory. Does not execute cases.",
			"inputSchema": map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			"annotations": map[string]any{"openWorldHint": false},
		},
		{
			"name":        "compare",
			"description": "Run one unit (optionally one case) and its prerequisites. The server does not write reports or evidence; configured commands and requests may have side effects.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"unit":               map[string]any{"type": "string", "description": "unit id"},
					"case":               map[string]any{"type": "string", "description": "case id; omit to compare every case"},
					"offline":            map[string]any{"type": "boolean", "description": "use captured baseline"},
					"require_provenance": map[string]any{"type": "boolean", "description": "require source and target references"},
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
					"offline":            map[string]any{"type": "boolean", "description": "use captured baselines"},
					"require_provenance": map[string]any{"type": "boolean", "description": "require source and target references"},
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
	case "ledger":
		return s.ledgerTool()
	case "compare":
		return s.compareTool(params.Arguments)
	case "gate":
		return s.gateTool(params.Arguments)
	default:
		return nil, &rpcError{Code: -32602, Message: fmt.Sprintf("unknown tool %q", params.Name)}
	}
}

func (s *server) ledgerTool() (any, *rpcError) {
	m, rerr := s.load()
	if rerr != nil {
		return nil, rerr
	}
	units, err := m.Select(nil)
	if err != nil {
		return nil, &rpcError{Code: -32603, Message: err.Error()}
	}
	return textResult(ledger.Entries(units), false), nil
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
		Unit              string `json:"unit"`
		Case              string `json:"case"`
		Offline           bool   `json:"offline"`
		RequireProvenance bool   `json:"require_provenance"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&args); err != nil {
		return nil, &rpcError{Code: -32602, Message: "invalid params: " + err.Error()}
	}
	if args.Unit == "" {
		return nil, &rpcError{Code: -32602, Message: "unit is required"}
	}
	selected, rerr := s.selectUnits([]string{args.Unit})
	if rerr != nil {
		return nil, rerr
	}
	if args.Case != "" {
		found := false
		for _, u := range selected {
			if u.ID != args.Unit {
				continue
			}
			cases, err := casefile.Load(s.root, u.Cases)
			if err != nil {
				return nil, &rpcError{Code: -32603, Message: "cannot load unit cases"}
			}
			for _, c := range cases {
				found = found || c.ID == args.Case
			}
		}
		if !found {
			return nil, &rpcError{Code: -32602, Message: fmt.Sprintf("case %q not found in unit %q", args.Case, args.Unit)}
		}
	}
	opts := gate.Options{NoEvidenceWrite: true, Offline: args.Offline, RequireProvenance: args.RequireProvenance}
	if args.Case != "" {
		opts.CaseUnit, opts.CaseID = args.Unit, args.Case
	}
	sum := gate.Run(s.root, selected, opts)
	report := buildReport(sum)
	isError := reportHasErrors(report)
	return textResult(report, isError), nil
}

func (s *server) gateTool(raw json.RawMessage) (any, *rpcError) {
	var args struct {
		Units             []string `json:"units"`
		Offline           bool     `json:"offline"`
		RequireProvenance bool     `json:"require_provenance"`
	}
	if len(raw) > 0 {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&args); err != nil {
			return nil, &rpcError{Code: -32602, Message: "invalid params: " + err.Error()}
		}
	}
	selected, rerr := s.selectUnits(args.Units)
	if rerr != nil {
		return nil, rerr
	}
	sum := gate.Run(s.root, selected, gate.Options{NoEvidenceWrite: true, Offline: args.Offline, RequireProvenance: args.RequireProvenance})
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
	behaviorUnits, aggregatePassed, aggregateUnits := sum.UnitCounts()
	if aggregateUnits > 0 {
		report.Summary["unitsTotal"] = behaviorUnits
		report.Summary["aggregatesPassed"] = aggregatePassed
		report.Summary["aggregatesTotal"] = aggregateUnits
	}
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
	if r.Exit == gate.ExitBroken {
		return true
	}
	for _, u := range r.Units {
		for _, c := range u.Cases {
			if c.Status == "ERROR" || c.Status == "BLOCKED" {
				return true
			}
		}
	}
	return false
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
