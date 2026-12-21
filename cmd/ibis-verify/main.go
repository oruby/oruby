// Command ibis-verify verifies parity between a compiled Ibis binary
// (ORUBY_IBIS_FAST=1) and its embedded Ruby/Rails fallback (ORUBY_IBIS_FAST=0),
// or runs a user's existing Rails test command against the live native binary.
package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/oruby/oruby/ibis/verify"
)

func main() {
	binary := flag.String("binary", "", "path to compiled Ibis executable")
	appDir := flag.String("app", ".", "Rails application directory")
	reportPath := flag.String("report", "", "path to ibis-compilation.json")
	pathsFlag := flag.String("paths", "", "comma-separated extra GET paths to verify")
	hostFlag := flag.String("host", "", "Host header to send with parity requests")
	fastURL := flag.String("fast-url", "", "existing ORUBY_IBIS_FAST=1 server URL")
	refURL := flag.String("ref-url", "", "existing ORUBY_IBIS_FAST=0 server URL")
	cmdFlag := flag.String("cmd", "", "user test command to run against live native binary (sets IBIS_TEST_URL)")
	flag.Parse()

	ctx := context.Background()
	if *cmdFlag != "" {
		if *binary == "" {
			fmt.Fprintln(os.Stderr, "-binary is required with -cmd")
			os.Exit(2)
		}
		if err := verify.RunUserTestsAgainstBinary(ctx, *binary, *appDir, nil, strings.Fields(*cmdFlag)); err != nil {
			fmt.Fprintf(os.Stderr, "ibis-verify: user tests failed: %v\n", err)
			os.Exit(1)
		}
		return
	}

	var cases []verify.Case
	if *reportPath != "" {
		loaded, err := verify.CasesFromReport(*reportPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ibis-verify: %v\n", err)
			os.Exit(2)
		}
		cases = append(cases, loaded...)
	}
	if *pathsFlag != "" {
		for _, p := range strings.Split(*pathsFlag, ",") {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			hdr := map[string]string{}
			if strings.HasSuffix(p, ".json") {
				hdr["Accept"] = "application/json"
			}
			cases = append(cases, verify.Case{Method: http.MethodGet, Path: p, Headers: hdr})
		}
	}
	if len(cases) == 0 {
		cases = append(cases, verify.Case{Method: http.MethodGet, Path: "/"})
	}
	if *hostFlag != "" {
		for i := range cases {
			if cases[i].Headers == nil {
				cases[i].Headers = map[string]string{}
			}
			cases[i].Headers["Host"] = *hostFlag
		}
	}

	var sum *verify.Summary
	var err error
	if *fastURL != "" && *refURL != "" {
		sum, err = verify.Compare(ctx, *fastURL, *refURL, cases)
	} else {
		if *binary == "" {
			fmt.Fprintln(os.Stderr, "provide either -binary or both -fast-url and -ref-url")
			os.Exit(2)
		}
		sum, err = verify.RunBinaryParity(ctx, *binary, *appDir, nil, cases)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "ibis-verify: %v\n", err)
		os.Exit(1)
	}

	for _, r := range sum.Results {
		tag := "PASS"
		if !r.Passed {
			tag = "FAIL"
		}
		mode := "fallback"
		if r.Native {
			mode = "native"
		}
		line := fmt.Sprintf("[%s] %s %s (%s, status=%d)", tag, r.Case.Method, r.Case.Path, mode, r.Status)
		if r.Diff != "" {
			line += " — " + r.Diff
		}
		fmt.Println(line)
	}
	fmt.Printf("Summary: %d/%d passed (%d native)\n", sum.Passed, sum.Total, sum.NativeHits)
	if sum.Failed > 0 {
		os.Exit(1)
	}
}
