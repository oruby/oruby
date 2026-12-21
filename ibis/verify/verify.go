// Package verify provides a reusable parity test harness for compiled Ibis
// Rails executables, comparing native Go execution (ORUBY_IBIS_FAST=1) against
// the embedded Ruby/Rails fallback (ORUBY_IBIS_FAST=0) or running user Rails
// tests directly against a live Ibis server.
package verify

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Case describes a single HTTP request to replay against both fast and reference servers.
type Case struct {
	Method       string
	Path         string
	Headers      map[string]string
	ExpectNative bool
}

// Result records the parity comparison outcome for one Case.
type Result struct {
	Case      Case
	Passed    bool
	Native    bool
	Status    int
	RefStatus int
	Diff      string
}

// Summary aggregates parity results and optional /__ibis_stats counters.
type Summary struct {
	Total      int
	Passed     int
	Failed     int
	NativeHits int
	Results    []Result
	Stats      map[string]int64
}

var (
	csrfMetaRx  = regexp.MustCompile(`(<meta name="csrf-token" content=")[^"]+(")`)
	csrfInputRx = regexp.MustCompile(`(<input[^>]*name="authenticity_token"[^>]*value=")[^"]+(")`)
	cspMetaRx   = regexp.MustCompile(`(<meta name="csp-nonce" content=")[^"]+(")`)
)

// MaskBody normalizes request-specific CSRF and CSP nonce tokens in HTML bodies
// so native and Ruby responses can be compared byte-for-byte.
func MaskBody(body []byte) []byte {
	out := csrfMetaRx.ReplaceAll(body, []byte(`${1}TOKEN${2}`))
	out = csrfInputRx.ReplaceAll(out, []byte(`${1}TOKEN${2}`))
	out = cspMetaRx.ReplaceAll(out, []byte(`${1}NONCE${2}`))
	return out
}

type compilationReport struct {
	Routes []struct {
		Verb    string `json:"verb"`
		Pattern string `json:"pattern"`
		Native  bool   `json:"native"`
	} `json:"routes"`
}

// CasesFromReport builds GET parity cases for all native literal routes in an
// ibis-compilation.json report.
func CasesFromReport(reportPath string) ([]Case, error) {
	data, err := os.ReadFile(reportPath)
	if err != nil {
		return nil, err
	}
	var report compilationReport
	if err := json.Unmarshal(data, &report); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var cases []Case
	for _, r := range report.Routes {
		if !r.Native || r.Verb != "GET" {
			continue
		}
		path := strings.TrimSuffix(r.Pattern, "(.:format)")
		if path == "" {
			path = "/"
		}
		if strings.ContainsAny(path, ":*()") || seen[path] {
			continue
		}
		seen[path] = true
		headers := map[string]string{}
		if strings.HasSuffix(path, ".json") {
			headers["Accept"] = "application/json"
		}
		cases = append(cases, Case{
			Method:       http.MethodGet,
			Path:         path,
			Headers:      headers,
			ExpectNative: true,
		})
	}
	return cases, nil
}

const defaultModernUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36"

var parityHeaders = []string{
	"Content-Type",
	"Cache-Control",
	"Vary",
	"X-Frame-Options",
	"X-Content-Type-Options",
	"Referrer-Policy",
}

func doRequest(ctx context.Context, client *http.Client, baseURL string, c Case) (int, http.Header, []byte, error) {
	method := c.Method
	if method == "" {
		method = http.MethodGet
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(baseURL, "/")+c.Path, nil)
	if err != nil {
		return 0, nil, nil, err
	}
	req.Host = "127.0.0.1"
	req.Header.Set("User-Agent", defaultModernUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	for k, v := range c.Headers {
		if strings.EqualFold(k, "Host") {
			req.Host = v
			continue
		}
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, nil, err
	}
	return resp.StatusCode, resp.Header, body, nil
}

// Compare replays each Case against refURL (ORUBY_IBIS_FAST=0) and fastURL
// (ORUBY_IBIS_FAST=1) and asserts status, header, and masked body parity.
func Compare(ctx context.Context, fastURL, refURL string, cases []Case) (*Summary, error) {
	client := &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	sum := &Summary{Total: len(cases), Results: make([]Result, 0, len(cases))}
	for _, c := range cases {
		refStatus, refHdr, refBody, err := doRequest(ctx, client, refURL, c)
		if err != nil {
			return nil, fmt.Errorf("reference request %s %s: %w", c.Method, c.Path, err)
		}
		fastStatus, fastHdr, fastBody, err := doRequest(ctx, client, fastURL, c)
		if err != nil {
			return nil, fmt.Errorf("fast request %s %s: %w", c.Method, c.Path, err)
		}
		native := fastHdr.Get("X-Ibis-Native") == "1"
		if native {
			sum.NativeHits++
		}
		res := Result{
			Case:      c,
			Native:    native,
			Status:    fastStatus,
			RefStatus: refStatus,
			Passed:    true,
		}
		switch {
		case fastStatus != refStatus:
			res.Passed = false
			res.Diff = fmt.Sprintf("status=%d ref=%d", fastStatus, refStatus)
		case c.ExpectNative && !native:
			res.Passed = false
			res.Diff = "expected X-Ibis-Native: 1"
		default:
			for _, h := range parityHeaders {
				if fastHdr.Get(h) != refHdr.Get(h) {
					res.Passed = false
					res.Diff = fmt.Sprintf("header %s=%q ref=%q", h, fastHdr.Get(h), refHdr.Get(h))
					break
				}
			}
			if res.Passed && !bytes.Equal(MaskBody(fastBody), MaskBody(refBody)) {
				res.Passed = false
				res.Diff = fmt.Sprintf("masked body differs (fast=%d bytes, ref=%d bytes)", len(fastBody), len(refBody))
			}
		}
		if res.Passed {
			sum.Passed++
		} else {
			sum.Failed++
		}
		sum.Results = append(sum.Results, res)
	}
	if _, _, statsBody, err := doRequest(ctx, client, fastURL, Case{Method: http.MethodGet, Path: "/__ibis_stats"}); err == nil {
		var m map[string]int64
		if json.Unmarshal(statsBody, &m) == nil {
			sum.Stats = m
		}
	}
	return sum, nil
}

func freePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

func appendMasterKeyEnv(appDir string, env []string) []string {
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok && k == "RAILS_MASTER_KEY" && v != "" {
			return env
		}
	}
	if appDir == "" {
		return env
	}
	data, err := os.ReadFile(filepath.Join(appDir, "config", "master.key"))
	if err != nil {
		return env
	}
	key := strings.TrimSpace(string(data))
	if key == "" {
		return env
	}
	return append(env, "RAILS_MASTER_KEY="+key)
}

func startServer(ctx context.Context, binary, appDir string, extraEnv []string) (string, func(), error) {
	port, err := freePort()
	if err != nil {
		return "", nil, err
	}
	cmd := exec.CommandContext(ctx, binary)
	cmd.Dir = appDir
	cmd.Env = append(os.Environ(), extraEnv...)
	cmd.Env = appendMasterKeyEnv(appDir, cmd.Env)
	cmd.Env = append(cmd.Env, fmt.Sprintf("PORT=%d", port))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return "", nil, err
	}
	stop := func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	client := &http.Client{Timeout: 500 * time.Millisecond}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			stop()
			return "", nil, ctx.Err()
		}
		resp, err := client.Get(baseURL + "/")
		if err == nil {
			_ = resp.Body.Close()
			return baseURL, stop, nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	stop()
	return "", nil, fmt.Errorf("server %s failed to become ready: %s", binary, stderr.String())
}

// RunBinaryParity launches binary twice (ORUBY_IBIS_FAST=0 and ORUBY_IBIS_FAST=1),
// replays cases against both, and returns the parity Summary.
func RunBinaryParity(ctx context.Context, binary, appDir string, env []string, cases []Case) (*Summary, error) {
	refEnv := append(append([]string(nil), env...), "ORUBY_IBIS_FAST=0")
	refURL, stopRef, err := startServer(ctx, binary, appDir, refEnv)
	if err != nil {
		return nil, fmt.Errorf("starting reference server: %w", err)
	}
	defer stopRef()

	fastEnv := append(append([]string(nil), env...), "ORUBY_IBIS_FAST=1", "ORUBY_IBIS_TRACE=1", "IBIS_STATS_PATH=/__ibis_stats")
	fastURL, stopFast, err := startServer(ctx, binary, appDir, fastEnv)
	if err != nil {
		return nil, fmt.Errorf("starting fast server: %w", err)
	}
	defer stopFast()

	return Compare(ctx, fastURL, refURL, cases)
}

//go:embed rails_test_proxy.rb
var RailsTestProxyScript string

// RunUserTestsAgainstBinary starts binary with ORUBY_IBIS_FAST=1 and executes
// testCmd (e.g. ["bin/rails", "test"]) with IBIS_TEST_URL set to the live server
// and RUBYOPT loading RailsTestProxyScript.
func RunUserTestsAgainstBinary(ctx context.Context, binary, appDir string, env []string, testCmd []string) error {
	if len(testCmd) == 0 {
		return fmt.Errorf("empty test command")
	}
	fastEnv := append(append([]string(nil), env...), "ORUBY_IBIS_FAST=1", "ORUBY_IBIS_TRACE=1", "IBIS_STATS_PATH=/__ibis_stats")
	fastURL, stopFast, err := startServer(ctx, binary, appDir, fastEnv)
	if err != nil {
		return err
	}
	defer stopFast()

	proxyFile, err := os.CreateTemp("", "ibis-test-proxy-*.rb")
	if err != nil {
		return fmt.Errorf("creating test proxy script: %w", err)
	}
	proxyPath := proxyFile.Name()
	if _, err := proxyFile.WriteString(RailsTestProxyScript); err != nil {
		_ = proxyFile.Close()
		_ = os.Remove(proxyPath)
		return fmt.Errorf("writing test proxy script: %w", err)
	}
	_ = proxyFile.Close()
	defer os.Remove(proxyPath)

	cmd := exec.CommandContext(ctx, testCmd[0], testCmd[1:]...)
	cmd.Dir = appDir
	cmd.Env = append(os.Environ(), env...)
	cmd.Env = appendMasterKeyEnv(appDir, cmd.Env)
	cmd.Env = append(cmd.Env, "IBIS_TEST_URL="+fastURL)
	rubyOpt := ""
	for _, kv := range cmd.Env {
		if k, v, ok := strings.Cut(kv, "="); ok && k == "RUBYOPT" {
			rubyOpt = v
		}
	}
	if rubyOpt != "" {
		rubyOpt += " -r" + proxyPath
	} else {
		rubyOpt = "-r" + proxyPath
	}
	cmd.Env = append(cmd.Env, "RUBYOPT="+rubyOpt)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
