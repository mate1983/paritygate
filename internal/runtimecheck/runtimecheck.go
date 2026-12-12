// Package runtimecheck verifies explicitly declared, unauthenticated loopback probes.
// Matching a response digest does not establish complete service or fixture identity.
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
	"regexp"
	"strings"
	"time"
)

const maxContract = 64 << 10
const maxResponse = 8 << 20

type Probe struct {
	ID      string `json:"id"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
	BaseEnv string `json:"base_env,omitempty"`
}
type Contract struct {
	Version int     `json:"version"`
	Probes  []Probe `json:"probes"`
}
type Checker struct {
	path   string
	digest string
	probes []Probe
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
	if c.Version != 1 || len(c.Probes) == 0 || len(c.Probes) > 32 {
		return nil, errors.New("runtime contract needs 1 to 32 probes")
	}
	seen := map[string]bool{}
	for _, p := range c.Probes {
		if p.ID == "" || len(p.ID) > 80 || seen[p.ID] {
			return nil, errors.New("runtime probe ids must be unique and nonempty")
		}
		seen[p.ID] = true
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
		digest, err := hex.DecodeString(p.SHA256)
		if err != nil || len(digest) != sha256.Size || strings.ToLower(p.SHA256) != p.SHA256 {
			return nil, errors.New("runtime probes need lowercase SHA-256 digests")
		}
	}
	sum := sha256.Sum256(data)
	return &Checker{path: path, digest: hex.EncodeToString(sum[:]), probes: c.Probes}, nil
}
func (c *Checker) Digest() string { return c.digest }
func (c *Checker) HasBinding() bool {
	for _, p := range c.probes {
		if p.BaseEnv != "" {
			return true
		}
	}
	return false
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
