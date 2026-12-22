// Command loadgen is a keep-alive HTTP load generator for mixed Rails
// workloads (bench/ibis/gate.py runs it).
//
// A mix file has one request per line: "weight class METHOD path [accept]".
// POST lines send -form (each %d becomes a unique number) plus the CSRF
// token scraped from the form whose action is -form-action on -token-page.
// The result is one line:
//
//	label | ALL rps=N p50=MS p95=MS p99=MS | errors=N | CLASS rps=... | ...
package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type reqSpec struct {
	weight int
	class  string
	method string
	path   string
	accept string
}

type sample struct {
	class string
	d     time.Duration
	ok    bool
}

func main() {
	base := flag.String("url", "http://127.0.0.1:45490", "server base URL")
	host := flag.String("host", "", "Host header (default: the URL's)")
	conc := flag.Int("c", 16, "concurrent keep-alive clients")
	dur := flag.Duration("d", 15*time.Second, "measured duration")
	warm := flag.Duration("warmup", 3*time.Second, "warmup duration")
	mixPath := flag.String("mix", "", "mix file")
	cookiePath := flag.String("cookie", "", "file holding the Cookie header (a signed-in session)")
	tokenPage := flag.String("token-page", "", "page holding the POST form")
	formAction := flag.String("form-action", "", "form action to take the token from")
	formFields := flag.String("form", "", "POST form fields, URL-encoded; %d becomes a unique number")
	label := flag.String("label", "", "row label")
	flag.Parse()

	specs := readMix(*mixPath)
	cookie := ""
	if *cookiePath != "" {
		cookie = strings.TrimSpace(readFile(*cookiePath))
	}
	tr := &http.Transport{MaxIdleConnsPerHost: *conc * 2, MaxConnsPerHost: *conc * 2, DisableCompression: true}
	client := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	token := ""
	for _, s := range specs {
		if s.method == "POST" {
			var err error
			if token, cookie, err = fetchToken(client, *base, *host, cookie, *tokenPage, *formAction); err != nil {
				fmt.Fprintln(os.Stderr, "token:", err)
				os.Exit(1)
			}
			break
		}
	}

	total := 0
	for _, s := range specs {
		total += s.weight
	}
	pick := func(r *rand.Rand) reqSpec {
		n := r.Intn(total)
		for _, s := range specs {
			if n < s.weight {
				return s
			}
			n -= s.weight
		}
		return specs[len(specs)-1]
	}

	var seq atomic.Int64
	run := func(d time.Duration, record bool) []sample {
		deadline := time.Now().Add(d)
		var mu sync.Mutex
		var all []sample
		var wg sync.WaitGroup
		for i := 0; i < *conc; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				r := rand.New(rand.NewSource(int64(i) + time.Now().UnixNano()))
				var local []sample
				for time.Now().Before(deadline) {
					s := pick(r)
					var body io.Reader
					if s.method == "POST" {
						form, _ := url.ParseQuery(strings.ReplaceAll(*formFields, "%d", fmt.Sprint(seq.Add(1))))
						form.Set("authenticity_token", token)
						body = strings.NewReader(form.Encode())
					}
					req, _ := http.NewRequest(s.method, *base+s.path, body)
					if *host != "" {
						req.Host = *host
					}
					if cookie != "" {
						req.Header.Set("Cookie", cookie)
					}
					req.Header.Set("Accept", s.accept)
					if s.method == "POST" {
						req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
						origin := *host
						if origin == "" {
							origin = req.URL.Host
						}
						req.Header.Set("Origin", "http://"+origin)
					}
					t0 := time.Now()
					resp, err := client.Do(req)
					ok := false
					if err == nil {
						_, _ = io.Copy(io.Discard, resp.Body)
						resp.Body.Close()
						ok = resp.StatusCode < 400
					}
					if record {
						local = append(local, sample{s.class, time.Since(t0), ok})
					}
				}
				mu.Lock()
				all = append(all, local...)
				mu.Unlock()
			}(i)
		}
		wg.Wait()
		return all
	}
	run(*warm, false)
	samples := run(*dur, true)
	report(*label, samples, *dur)
}

func report(label string, samples []sample, dur time.Duration) {
	byClass := map[string][]time.Duration{}
	var allD []time.Duration
	errs := 0
	for _, s := range samples {
		if !s.ok {
			errs++
		}
		byClass[s.class] = append(byClass[s.class], s.d)
		allD = append(allD, s.d)
	}
	pct := func(ds []time.Duration, p float64) string {
		if len(ds) == 0 {
			return "-"
		}
		return fmt.Sprintf("%.1f", float64(ds[int(float64(len(ds)-1)*p)].Microseconds())/1000)
	}
	line := func(name string, ds []time.Duration) string {
		sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
		return fmt.Sprintf("%s rps=%.0f p50=%s p95=%s p99=%s", name, float64(len(ds))/dur.Seconds(), pct(ds, .50), pct(ds, .95), pct(ds, .99))
	}
	out := []string{label, line("ALL", allD), fmt.Sprintf("errors=%d", errs)}
	classes := make([]string, 0, len(byClass))
	for c := range byClass {
		classes = append(classes, c)
	}
	sort.Strings(classes)
	for _, c := range classes {
		out = append(out, line(c, byClass[c]))
	}
	fmt.Println(strings.Join(out, " | "))
}

var formToken = regexp.MustCompile(`(?s)<form[^>]*action="([^"]+)"[^>]*>.*?name="authenticity_token" value="([^"]+)"`)

func fetchToken(client *http.Client, base, host, cookie, page, action string) (string, string, error) {
	req, _ := http.NewRequest("GET", base+page, nil)
	if host != "" {
		req.Host = host
	}
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	req.Header.Set("Accept", "text/html")
	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	jar := map[string]string{}
	var order []string
	for _, kv := range strings.Split(cookie, "; ") {
		if kv == "" {
			continue
		}
		k, v, _ := strings.Cut(kv, "=")
		jar[k] = v
		order = append(order, k)
	}
	for _, c := range resp.Cookies() {
		if _, ok := jar[c.Name]; !ok {
			order = append(order, c.Name)
		}
		jar[c.Name] = c.Value
	}
	var parts []string
	for _, k := range order {
		parts = append(parts, k+"="+jar[k])
	}
	for _, m := range formToken.FindAllStringSubmatch(string(b), -1) {
		if m[1] == action {
			return m[2], strings.Join(parts, "; "), nil
		}
	}
	return "", "", fmt.Errorf("no form for %s on %s (status %d)", action, page, resp.StatusCode)
}

func readMix(path string) []reqSpec {
	var specs []reqSpec
	sc := bufio.NewScanner(strings.NewReader(readFile(path)))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 4 || strings.HasPrefix(f[0], "#") {
			continue
		}
		var w int
		fmt.Sscan(f[0], &w)
		accept := "text/html"
		if len(f) > 4 {
			accept = f[4]
		}
		specs = append(specs, reqSpec{w, f[1], f[2], f[3], accept})
	}
	return specs
}

func readFile(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	return string(b)
}
