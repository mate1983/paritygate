// Package runtimecheck verifies declared loopback probes or process artifacts.
// A matching declaration does not establish complete runtime or fixture identity.
package runtimecheck

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/mate1983/paritygate/internal/casefile"
	"github.com/mate1983/paritygate/internal/compare"
	"github.com/mate1983/paritygate/internal/manifest"
)

const maxContract = 64 << 10
const maxResponse = 8 << 20

type Probe struct {
	ID      string `json:"id"`
	Role    string `json:"role,omitempty"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
	BaseEnv string `json:"base_env,omitempty"`
}
type Contract struct {
	Version   int       `json:"version"`
	Probes    []Probe   `json:"probes,omitempty"`
	Processes []Process `json:"processes,omitempty"`
}

// Artifact identifies a file used by a process. Undeclared dependencies are
// outside the contract and must be independently inventoried.
type Artifact struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Kind   string `json:"kind,omitempty"`
}

// Process binds one comparison side to an exact executable and argument list.
type Process struct {
	Role        string            `json:"role"`
	Argv        []string          `json:"argv"`
	SHA256      string            `json:"sha256"`
	Artifacts   []Artifact        `json:"artifacts"`
	Environment map[string]string `json:"environment,omitempty"`
}
type Checker struct {
	path      string
	digest    string
	probes    []Probe
	processes []Process
}

func Load(path string) (*Checker, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxContract {
		return nil, errors.New("runtime contract must be a regular bounded file")
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) > maxContract {
		return nil, errors.New("cannot read runtime contract")
	}
	if compare.ValidateJSON(data) != nil {
		return nil, errors.New("invalid or ambiguous runtime contract")
	}
	var c Contract
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&c); err != nil {
		return nil, errors.New("invalid runtime contract")
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return nil, errors.New("invalid runtime contract trailing data")
	}
	if c.Version == 1 {
		if len(c.Probes) == 0 || len(c.Probes) > 32 || len(c.Processes) != 0 {
			return nil, errors.New("runtime contract needs 1 to 32 probes")
		}
	} else if c.Version == 2 {
		if len(c.Probes) != 0 || len(c.Processes) < 2 || len(c.Processes) > 256 {
			return nil, errors.New("process contract needs baseline and candidate commands")
		}
		roles := map[string]bool{}
		commands := map[string]bool{}
		for _, p := range c.Processes {
			if (p.Role != "baseline" && p.Role != "candidate") || len(p.Argv) == 0 || len(p.Argv) > 64 || !filepath.IsAbs(p.Argv[0]) || !validDigest(p.SHA256) || len(p.Artifacts) == 0 || len(p.Artifacts) > 64 {
				return nil, errors.New("invalid process identity or command")
			}
			roles[p.Role] = true
			for _, arg := range p.Argv {
				if strings.ContainsRune(arg, 0) || len(arg) > 8192 {
					return nil, errors.New("invalid process argument")
				}
			}
			key := p.Role + "\x00" + strings.Join(p.Argv, "\x00")
			if commands[key] {
				return nil, errors.New("duplicate process command")
			}
			commands[key] = true
			for _, a := range p.Artifacts {
				if !filepath.IsAbs(a.Path) || !validDigest(a.SHA256) || (a.Kind != "" && a.Kind != "file" && a.Kind != "tree") {
					return nil, errors.New("invalid process artifact")
				}
			}
			for key, value := range p.Environment {
				if !regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`).MatchString(key) || strings.ContainsRune(value, 0) {
					return nil, errors.New("invalid process environment")
				}
			}
		}
		if !roles["baseline"] || !roles["candidate"] {
			return nil, errors.New("process contract needs both comparison roles")
		}
	} else {
		return nil, errors.New("unsupported runtime contract version")
	}
	seen := map[string]bool{}
	for _, p := range c.Probes {
		if p.ID == "" || len(p.ID) > 80 || seen[p.ID] {
			return nil, errors.New("runtime probe ids must be unique and nonempty")
		}
		seen[p.ID] = true
		if p.Role != "" && p.Role != "baseline" && p.Role != "candidate" {
			return nil, errors.New("invalid runtime probe role")
		}
		if p.Role != "" && p.BaseEnv == "" {
			return nil, errors.New("a role-bound runtime probe needs a base environment")
		}
		if p.BaseEnv != "" && !regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`).MatchString(p.BaseEnv) {
			return nil, errors.New("invalid runtime environment binding")
		}
		u, err := url.Parse(p.URL)
		if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Hostname() == "" {
			return nil, errors.New("runtime probes must use credential-free loopback HTTP URLs")
		}
		ip := net.ParseIP(u.Hostname())
		if ip == nil || !ip.IsLoopback() {
			return nil, errors.New("runtime probes require a literal loopback address")
		}
		if !validDigest(p.SHA256) {
			return nil, errors.New("runtime probes need lowercase SHA-256 digests")
		}
	}
	sum := sha256.Sum256(data)
	return &Checker{path: path, digest: hex.EncodeToString(sum[:]), probes: c.Probes, processes: c.Processes}, nil
}
func (c *Checker) Digest() string { return c.digest }
func (c *Checker) HasBinding() bool {
	if len(c.processes) >= 2 {
		return true
	}
	roles := map[string]bool{}
	for _, p := range c.probes {
		if p.BaseEnv != "" {
			roles[p.Role] = true
		}
	}
	return roles["baseline"] && roles["candidate"]
}

// Binding ties an exact command to the non-inherited environment it receives.
type Binding struct {
	Role        string
	Argv        []string
	Environment []string
}

// ProcessBindings returns the bound process commands. Nil means HTTP probes.
func (c *Checker) ProcessBindings() []Binding {
	if len(c.processes) == 0 {
		return nil
	}
	out := make([]Binding, 0, len(c.processes))
	for _, p := range c.processes {
		env := make([]string, 0, len(p.Environment))
		for name, value := range p.Environment {
			env = append(env, name+"="+value)
		}
		sort.Strings(env)
		out = append(out, Binding{Role: p.Role, Argv: append([]string(nil), p.Argv...), Environment: env})
	}
	return out
}

// MatchBinding finds the unique role/argv binding and returns its environment.
func MatchBinding(bindings []Binding, role string, argv []string) ([]string, bool) {
	for _, binding := range bindings {
		if binding.Role == role && slices.Equal(binding.Argv, argv) {
			return binding.Environment, true
		}
	}
	return nil, false
}

func validDigest(value string) bool {
	digest, err := hex.DecodeString(value)
	return err == nil && len(digest) == sha256.Size && strings.ToLower(value) == value
}

// ValidateUnits binds each selected comparison side to its declared runtime.
// Probe contracts bind HTTP origins; process contracts bind exact commands.
func (c *Checker) ValidateUnits(root string, units []manifest.Unit) error {
	_, err := c.ValidateUnitsWithDigests(root, units)
	return err
}

// ValidateUnitsWithDigests returns the hash of the exact bytes validated for
// each included case file, so later snapshots and execution can reject swaps.
func (c *Checker) ValidateUnitsWithDigests(root string, units []manifest.Unit) (map[string]string, error) {
	digests := make(map[string]string)
	for _, u := range units {
		if u.EffectiveScope() != "included" || u.Cases == "" {
			continue
		}
		cases, digest, err := casefile.LoadWithDigest(root, u.Cases)
		if err != nil {
			return nil, fmt.Errorf("cannot load runtime-bound cases")
		}
		for _, item := range cases {
			if len(c.probes) != 0 {
				if item.Mode() != casefile.ModeHTTP {
					return nil, errors.New("HTTP probes cannot bind command cases")
				}
				for _, side := range []struct {
					role    string
					request *casefile.HTTPRequest
				}{
					{"baseline", item.Baseline.HTTP}, {"candidate", item.Candidate.HTTP},
				} {
					if side.request == nil || !c.matchesProbe(side.role, side.request.URL) {
						return nil, fmt.Errorf("%s HTTP origin does not match a role-bound probe", side.role)
					}
				}
				continue
			}
			if item.Mode() == casefile.ModeHTTP {
				return nil, errors.New("process contract cannot bind HTTP cases")
			}
			for _, side := range []struct {
				role string
				casefile.Side
			}{{"baseline", item.Baseline}, {"candidate", item.Candidate}} {
				var matched *Process
				for i := range c.processes {
					p := &c.processes[i]
					if p.Role == side.role && slices.Equal(side.Argv, p.Argv) {
						matched = p
						break
					}
				}
				if matched == nil {
					return nil, fmt.Errorf("%s command does not match process contract", side.role)
				}
				if side.role == "baseline" && item.AdapterContract == "java-oracle-v1" {
					if err := validateJavaClasspath(*matched); err != nil {
						return nil, err
					}
				}
				if len(side.Env) != 0 {
					return nil, fmt.Errorf("%s case cannot override process environment", side.role)
				}
			}
		}
		digests[u.ID] = digest
	}
	return digests, nil
}

func (c *Checker) matchesProbe(role, rawURL string) bool {
	target, err := url.Parse(rawURL)
	if err != nil || target.User != nil || target.Scheme == "" || target.Host == "" {
		return false
	}
	for _, probe := range c.probes {
		if probe.Role != role || probe.BaseEnv == "" {
			continue
		}
		identity, err := url.Parse(probe.URL)
		if err == nil && target.Scheme == identity.Scheme && strings.EqualFold(target.Host, identity.Host) {
			return true
		}
	}
	return false
}

func validateJavaClasspath(p Process) error {
	if len(p.Argv) < 7 || (p.Argv[1] != "-cp" && p.Argv[1] != "-classpath") || p.Argv[3] != "ParityOracle" {
		return errors.New("Java oracle process must bind its direct classpath command")
	}
	paths := filepath.SplitList(p.Argv[2])
	if len(paths) == 0 {
		return errors.New("Java oracle classpath is empty")
	}
	for _, path := range paths {
		if !filepath.IsAbs(path) || strings.Contains(path, "*") {
			return errors.New("Java oracle classpath must use explicit absolute paths")
		}
		info, err := os.Lstat(path)
		if err != nil || (!info.IsDir() && !info.Mode().IsRegular()) {
			return errors.New("Java oracle classpath is unavailable")
		}
		wantKind := "file"
		if info.IsDir() {
			wantKind = "tree"
		}
		found := false
		for _, artifact := range p.Artifacts {
			kind := artifact.Kind
			if kind == "" {
				kind = "file"
			}
			if filepath.Clean(artifact.Path) == filepath.Clean(path) && kind == wantKind {
				found = true
			}
		}
		if !found {
			return errors.New("Java oracle classpath is not fully bound")
		}
	}
	return nil
}

func (c *Checker) Verify() error {
	info, err := os.Lstat(c.path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxContract {
		return errors.New("runtime contract unavailable")
	}
	current, err := os.ReadFile(c.path)
	if err != nil || len(current) > maxContract {
		return errors.New("runtime contract unavailable")
	}
	sum := sha256.Sum256(current)
	if hex.EncodeToString(sum[:]) != c.digest {
		return errors.New("runtime contract changed")
	}
	type digest struct{ kind, sum string }
	cache := map[string]digest{}
	fingerprint := func(path string) (digest, error) {
		if value, ok := cache[path]; ok {
			return value, nil
		}
		kind, sum, err := DigestPath(path)
		value := digest{kind: kind, sum: sum}
		if err == nil {
			cache[path] = value
		}
		return value, err
	}
	for _, p := range c.processes {
		executable, err := fingerprint(p.Argv[0])
		if err != nil || executable.kind != "file" || executable.sum != p.SHA256 {
			return fmt.Errorf("%s executable identity mismatch", p.Role)
		}
		for _, a := range p.Artifacts {
			actual, err := fingerprint(a.Path)
			wantKind := a.Kind
			if wantKind == "" {
				wantKind = "file"
			}
			if err != nil || actual.kind != wantKind || actual.sum != a.SHA256 {
				return fmt.Errorf("%s artifact identity mismatch", p.Role)
			}
		}
	}
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	for _, p := range c.probes {
		if p.BaseEnv != "" {
			base, err := url.Parse(os.Getenv(p.BaseEnv))
			target, _ := url.Parse(p.URL)
			if err != nil || base.User != nil || base.RawQuery != "" || base.Fragment != "" || (base.Path != "" && base.Path != "/") || base.Scheme != target.Scheme || !strings.EqualFold(base.Host, target.Host) {
				return fmt.Errorf("runtime probe %s environment binding mismatch", p.ID)
			}
		}
		response, err := client.Get(p.URL)
		if err != nil {
			return fmt.Errorf("runtime probe %s failed", p.ID)
		}
		b, readErr := io.ReadAll(io.LimitReader(response.Body, maxResponse+1))
		response.Body.Close()
		if readErr != nil || response.StatusCode != http.StatusOK || len(b) > maxResponse {
			return fmt.Errorf("runtime probe %s did not return a bounded HTTP 200 response", p.ID)
		}
		actual := sha256.Sum256(b)
		if hex.EncodeToString(actual[:]) != p.SHA256 {
			return fmt.Errorf("runtime probe %s identity mismatch", p.ID)
		}
	}
	return nil
}
