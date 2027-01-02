package main

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgproto3"

	"github.com/oruby/oruby"
)

// TestRailsShortcutsRealGems runs programs over the installed gems of Rails
// itself with pure's Rails shortcuts (pure/idioms.go) off and on, and
// compares what they print. The parity tests in pure run copies of the
// methods, small enough to be always there; a copy that says something else
// than the gem shows only here.
func TestRailsShortcutsRealGems(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	orubycBin := filepath.Join(root, "bin", "orubyc")
	if _, err := os.Stat(orubycBin); err != nil {
		t.Skipf("bin/orubyc not built: %v", err)
	}
	home, _ := os.UserHomeDir()
	gemsDir := filepath.Join(home, ".local", "share", "mise", "installs", "ruby", "4.0.10", "lib", "ruby", "gems", "4.0.0", "gems")
	if _, err := os.Stat(filepath.Join(gemsDir, "activerecord-8.1.4.1", "lib")); err != nil {
		t.Skipf("Rails 8.1 gems not found under %s", gemsDir)
	}
	scripts, err := filepath.Abs(filepath.Join("testdata", "rails_shortcuts"))
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	for name, text := range map[string]string{
		"oruby.yml": "entrypoint: app.rb\ninclude: [app.rb]\n",
		"app.rb":    railsGemsBoot + "load ENV.fetch(\"SCRIPT\")\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("ORUBY_SRC", root)
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	exe := filepath.Join(dir, "app")
	if code := runBuildSubcommand(mrb, "oruby", []string{"--target=exe", "--runtime=pure", "--go-ext=sqlite3,pg", "--no-gems", "-o", exe + ".orb", dir}); code != 0 {
		t.Fatalf("oruby build failed with code %d", code)
	}
	port := startColumnServer(t)

	for _, c := range []struct {
		name, script, env string
		// ran are lines of the stats, whose first number is what Go did
		// alone; its last is what it did differently, if that is counted
		ran []string
		min int // by Go, at least
		// differ is how often Go may have disagreed with Ruby and left the
		// case to it from then on
		differ string
	}{
		{"arel", "arel.rb", "", []string{"Arel queries: ", "Relations by Go: "}, 200, "0"},
		// a missing key with markup, whose title Rails escapes, in two locales
		{"routes", "routes.rb", "", []string{"Route helpers: "}, 3000, "0"},
		{"pluck", "pluck.rb", "", []string{"Repeated plucks: "}, 100, "0"},
		{"records", "records.rb", "", []string{"Records by Go: "}, 3000, ""},
		{"assets", "assets.rb", "", []string{"Asset tags: "}, 1000, "0"},
		{"assets_checked", "assets.rb", "ORUBY_ASSETS_CHECK=1", nil, 0, "0"},
		{"cookies", "cookies.rb", "", []string{"Cookies by Go: "}, 500, ""},
		{"i18n", "i18n.rb", "", []string{"Translations: "}, 1000, "2"},
		{"results", "results.rb", "", []string{"Query results: "}, 50, "0"},
		{"results_gem_map", "results.rb", "REAL_MAP=1", []string{"Query results: "}, 50, "0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			stats := filepath.Join(t.TempDir(), "stats")
			run := func(env ...string) string {
				cmd := exec.Command(exe)
				cmd.Dir = t.TempDir()
				cmd.Env = append(os.Environ(), append(env, c.env, "SCRIPT="+filepath.Join(scripts, c.script), "RAILS_GEMS_DIR="+gemsDir,
					"PG_PORT="+strconv.Itoa(port), "ORUBY_EVAL_COMPILER="+orubycBin)...)
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("%v\n%s", err, out[:min(len(out), 1500)])
				}
				return string(out)
			}
			ruby := strings.Split(run("ORUBY_IDIOMS=off"), "\n")
			fast := strings.Split(run("ORUBY_IDIOM_STATS="+stats), "\n")
			differ := 0
			for i := range max(len(ruby), len(fast)) {
				r, f := "(nothing)", "(nothing)"
				if i < len(ruby) {
					r = ruby[i]
				}
				if i < len(fast) {
					f = fast[i]
				}
				if r != f {
					if differ++; differ <= 5 {
						t.Errorf("line %d\nruby: %s\nfast: %s", i+1, r, f)
					}
				}
			}
			t.Logf("%d results, %d differ", len(ruby), differ)
			text, err := os.ReadFile(stats)
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range c.ran {
				line := regexp.MustCompile(regexp.QuoteMeta(name) + ".*").FindString(string(text))
				t.Log(line)
				numbers := regexp.MustCompile(`\d+`).FindAllString(line, -1)
				if len(numbers) == 0 {
					t.Errorf("no %q in the stats:\n%s", name, text)
					continue
				}
				if n, _ := strconv.Atoi(numbers[0]); n < c.min {
					t.Errorf("Go did only %d, want %d:\n%s", n, c.min, text)
				}
				if strings.Contains(line, "differed") && numbers[len(numbers)-1] != c.differ {
					t.Errorf("Go and Ruby differed: %s", line)
				}
			}
		})
	}
}

// startColumnServer is a PostgreSQL server that answers a query
// "name:oid:modifier,...|value,...|..." with these columns and rows.
func startColumnServer(t *testing.T) int {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go serveColumns(conn)
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

func serveColumns(conn net.Conn) {
	defer conn.Close()
	be := pgproto3.NewBackend(conn, conn)
	for {
		m, err := be.ReceiveStartupMessage()
		if err != nil {
			return
		}
		if _, ok := m.(*pgproto3.SSLRequest); !ok {
			break
		}
		conn.Write([]byte{'N'})
	}
	be.Send(&pgproto3.AuthenticationOk{})
	be.Send(&pgproto3.ParameterStatus{Name: "server_version", Value: "16.4"})
	be.Send(&pgproto3.ParameterStatus{Name: "client_encoding", Value: "UTF8"})
	be.Send(&pgproto3.BackendKeyData{ProcessID: 1, SecretKey: []byte{0, 0, 0, 1}})
	be.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
	for be.Flush() == nil {
		m, err := be.Receive()
		if err != nil {
			return
		}
		q, ok := m.(*pgproto3.Query)
		if !ok {
			return
		}
		parts := strings.Split(q.String, "|")
		if parts[0] == "" {
			be.Send(&pgproto3.CommandComplete{CommandTag: []byte("UPDATE 7")})
			be.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
			continue
		}
		var fields []pgproto3.FieldDescription
		for _, col := range strings.Split(parts[0], ",") {
			f := strings.Split(col, ":")
			oid, _ := strconv.Atoi(f[1])
			mod, _ := strconv.Atoi(f[2])
			fields = append(fields, pgproto3.FieldDescription{Name: []byte(f[0]), DataTypeOID: uint32(oid), DataTypeSize: -1, TypeModifier: int32(mod)})
		}
		be.Send(&pgproto3.RowDescription{Fields: fields})
		for _, row := range parts[1:] {
			var values [][]byte
			for _, v := range strings.Split(row, ",") {
				values = append(values, []byte(v))
			}
			be.Send(&pgproto3.DataRow{Values: values})
		}
		be.Send(&pgproto3.CommandComplete{CommandTag: fmt.Appendf(nil, "SELECT %d", len(parts)-1)})
		be.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
	}
}
