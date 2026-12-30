//go:build oruby_pure

package etc

import (
	"bufio"
	_ "embed"
	"os"
	"os/user"
	"runtime"
	"strconv"
	"strings"

	"github.com/oruby/oruby/gem/rb"
	"github.com/oruby/oruby/pure"
)

//go:embed etc.rb
var etcRb []byte

// Etc without libc: users and groups are those of /etc/passwd and /etc/group,
// and what os/user knows beyond them (macOS keeps people elsewhere; their
// shell and a group's members are then not known). Windows has neither: the
// lookups raise ArgumentError. There is no sysconf or confstr.
func init() {
	pure.LazyGem("etc", func(mrb *pure.MrbState) any {
		mod := mrb.DefineModule("Etc")
		def := func(name string, n int, f func(arg pure.Value) pure.Value) {
			mod.DefineClassMethod(name, func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
				return f(mrb.GetArgsFirst())
			}, mrb.ArgsReq(n))
		}
		byName := func(row func(string) []any) func(pure.Value) pure.Value {
			return func(arg pure.Value) pure.Value {
				s, err := rb.Str(mrb, arg)
				if err != nil {
					return rb.TypeError(mrb, err).Value()
				}
				return rowValue(mrb, row(s))
			}
		}
		byID := func(row func(string) []any) func(pure.Value) pure.Value {
			return func(arg pure.Value) pure.Value {
				n, err := rb.Int(mrb, arg)
				if err != nil {
					return rb.TypeError(mrb, err).Value()
				}
				return rowValue(mrb, row(strconv.FormatInt(n, 10)))
			}
		}
		def("__getpwnam", 1, byName(func(name string) []any {
			if r := find("/etc/passwd", 0, name, passwdRow); r != nil {
				return r
			}
			return userRow(user.Lookup(name))
		}))
		def("__getpwuid", 1, byID(func(id string) []any {
			if r := find("/etc/passwd", 2, id, passwdRow); r != nil {
				return r
			}
			return userRow(user.LookupId(id))
		}))
		def("__getgrnam", 1, byName(func(name string) []any {
			if r := find("/etc/group", 0, name, groupRow); r != nil {
				return r
			}
			return groupOf(user.LookupGroup(name))
		}))
		def("__getgrgid", 1, byID(func(id string) []any {
			if r := find("/etc/group", 2, id, groupRow); r != nil {
				return r
			}
			return groupOf(user.LookupGroupId(id))
		}))
		// the entries still to come of Etc.getpwent and getgrent
		database := func(kind, path string, row func([]string) []any) {
			var rest [][]any
			open := false
			def("__get"+kind, 0, func(pure.Value) pure.Value {
				if !open {
					rest, open = rows(path, row), true
				}
				if len(rest) == 0 {
					return mrb.NilValue()
				}
				r := rest[0]
				rest = rest[1:]
				return rowValue(mrb, r)
			})
			restart := func(pure.Value) pure.Value { rest, open = nil, false; return mrb.NilValue() }
			def("set"+kind, 0, restart)
			def("end"+kind, 0, restart)
		}
		database("pwent", "/etc/passwd", passwdRow)
		database("grent", "/etc/group", groupRow)
		def("__getlogin", 0, func(pure.Value) pure.Value {
			for _, name := range []string{"USER", "USERNAME"} {
				if u := os.Getenv(name); u != "" {
					return mrb.StrNew(u)
				}
			}
			if u, err := user.Current(); err == nil {
				return mrb.StrNew(u.Username)
			}
			return mrb.NilValue()
		})
		def("nprocessors", 0, func(pure.Value) pure.Value { return pure.IntValue(int64(runtime.NumCPU())) })
		def("systmpdir", 0, func(pure.Value) pure.Value {
			dir := os.TempDir()
			if len(dir) > 1 {
				dir = strings.TrimSuffix(dir, "/")
			}
			return mrb.StrNew(dir)
		})
		def("uname", 0, func(pure.Value) pure.Value {
			h := mrb.HashNew()
			host, _ := os.Hostname()
			mrb.HashSet(h, pure.SymbolValue(mrb.Intern("sysname")), mrb.StringValue(runtime.GOOS))
			mrb.HashSet(h, pure.SymbolValue(mrb.Intern("nodename")), mrb.StringValue(host))
			mrb.HashSet(h, pure.SymbolValue(mrb.Intern("machine")), mrb.StringValue(runtime.GOARCH))
			for _, kv := range platformUname() {
				mrb.HashSet(h, pure.SymbolValue(mrb.Intern(kv[0])), mrb.StringValue(kv[1]))
			}
			return h
		})
		return rb.LoadRubyE(mrb, "etc.rb", etcRb)
	})
}

func rowValue(mrb *pure.MrbState, row []any) pure.Value {
	if row == nil {
		return mrb.NilValue()
	}
	return mrb.Value(row)
}

// rows are the entries of a colon-separated database file.
func rows(path string, row func([]string) []any) [][]any {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var all [][]any
	for in := bufio.NewScanner(f); in.Scan(); {
		line := in.Text()
		if line == "" || line[0] == '#' {
			continue
		}
		if r := row(strings.Split(line, ":")); r != nil {
			all = append(all, r)
		}
	}
	return all
}

// find is the first entry whose field has the text value.
func find(path string, field int, value string, row func([]string) []any) []any {
	found := rows(path, func(fields []string) []any {
		if field >= len(fields) || fields[field] != value {
			return nil
		}
		return row(fields)
	})
	if len(found) == 0 {
		return nil
	}
	return found[0]
}

func passwdRow(f []string) []any {
	if len(f) < 7 {
		return nil
	}
	return passwd(f[0], f[1], f[2], f[3], f[4], f[5], f[6])
}

func groupRow(f []string) []any {
	if len(f) < 4 {
		return nil
	}
	members := []any{}
	for _, m := range strings.Split(f[3], ",") {
		if m != "" {
			members = append(members, m)
		}
	}
	return []any{f[0], f[1], number(f[2]), members}
}

func userRow(u *user.User, err error) []any {
	if err != nil || runtime.GOOS == "windows" {
		return nil
	}
	return passwd(u.Username, "*", u.Uid, u.Gid, u.Name, u.HomeDir, nil)
}

func groupOf(g *user.Group, err error) []any {
	if err != nil || runtime.GOOS == "windows" {
		return nil
	}
	return []any{g.Name, "*", number(g.Gid), []any{}}
}

// passwd has the BSD fields change, uclass and expire last, where there are.
func passwd(name, password, uid, gid, gecos, dir string, shell any) []any {
	var extra any
	if runtime.GOOS == "darwin" {
		extra = []any{0, "", 0}
	}
	return []any{name, password, number(uid), number(gid), gecos, dir, shell, extra}
}

func number(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}
