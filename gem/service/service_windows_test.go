//go:build windows

package service

import (
	"reflect"
	"testing"
)

func TestParseInstall(t *testing.T) {
	o, err := parseInstall([]string{"web", "--dir", `C:\app`, "--secret", "RAILS_MASTER_KEY", "--secret=DB",
		"--env", "RAILS_ENV=production", "--env=A=b=c", "--stop-timeout=45", "--manual", "--", "bin/rails", "server", "-e", "production"})
	if err != nil {
		t.Fatal(err)
	}
	want := &installOptions{name: "web", dir: `C:\app`, secrets: []string{"RAILS_MASTER_KEY", "DB"}, env: []string{"RAILS_ENV=production", "A=b=c"}, stopTimeout: 45,
		manual: true, command: []string{"bin/rails", "server", "-e", "production"}}
	if !reflect.DeepEqual(o, want) {
		t.Fatalf("got %+v", o)
	}
	for _, bad := range [][]string{{}, {"web", "--bogus"}, {"web", "--stop-timeout", "0"}, {"web", "--dir"},
		{"web", "extra"}, {"web", "--", "a", ""}, {"web", "--env", "NOVALUE"}, {"web", "--env", "Path=x"}} {
		if _, err := parseInstall(bad); err == nil {
			t.Errorf("parseInstall(%q) succeeded", bad)
		}
	}
	for in, want := range map[string]string{"": `NT SERVICE\web`, "virtual": `NT SERVICE\web`,
		"LocalService": `NT AUTHORITY\LocalService`, "networkservice": `NT AUTHORITY\NetworkService`, "LocalSystem": "LocalSystem"} {
		if got, err := accountName(in, "web"); err != nil || got != want {
			t.Errorf("accountName(%q) = %q, %v", in, got, err)
		}
	}
	if _, err := accountName(`DOMAIN\user`, "web"); err == nil {
		t.Errorf("accountName of a user account succeeded")
	}
}

func TestDPAPIRoundTrip(t *testing.T) {
	for _, machine := range []bool{true, false} {
		blob, err := protect([]byte("s3cret"), "Web", machine)
		if err != nil && !machine {
			// a logon without a password (ssh with a key) has no user key
			t.Logf("user scope unavailable here: %v", err)
			continue
		}
		if err != nil {
			t.Fatalf("machine=%v: %v", machine, err)
		}
		if got, err := unprotect(blob, "web"); err != nil || string(got) != "s3cret" {
			t.Fatalf("machine=%v: %q, %v", machine, got, err)
		}
		if _, err := unprotect(blob, "other"); err == nil {
			t.Fatalf("machine=%v: another service's name decrypted it", machine)
		}
	}
}
