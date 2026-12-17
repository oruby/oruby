package main

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// platformArgs: the command line as MRI's rb_w32_cmdvector splits it, not
// as the C runtime does: a single-quoted part is quoted too (ruby -e 'p 1'
// from cmd.exe, as mspec's ruby_exe runs it), and an unquoted argument
// with a wildcard is expanded when it matches files
func platformArgs(args []string) []string {
	line := windows.UTF16PtrToString(windows.GetCommandLine())
	if line == "" {
		return args
	}
	out := splitCmdLine(line)
	if len(out) == 0 {
		return args
	}
	out[0] = args[0] // the program, as Go found it
	return out
}

// splitCmdLine is rb_w32_cmdvector's splitting: arguments end at unquoted
// blanks; '...' quotes everything literally; "..." quotes with the
// backslash rules of the C runtime (2n backslashes and a quote: n and the
// quote toggles; 2n+1: n and a literal quote); "" inside "..." is a quote
func splitCmdLine(line string) []string {
	var out []string
	i, n := 0, len(line)
	for {
		for i < n && (line[i] == ' ' || line[i] == '\t' || line[i] == '\n') {
			i++
		}
		if i >= n {
			return out
		}
		var b strings.Builder
		var quote byte
		glob := false
		for i < n {
			c := line[i]
			if quote == 0 && (c == ' ' || c == '\t' || c == '\n') {
				break
			}
			switch {
			case c == '\\' && quote != '\'':
				slashes := 0
				for i < n && line[i] == '\\' {
					slashes++
					i++
				}
				if i < n && line[i] == '"' {
					b.WriteString(strings.Repeat(`\`, slashes/2))
					if slashes%2 == 1 {
						b.WriteByte('"')
						i++
					}
					continue
				}
				b.WriteString(strings.Repeat(`\`, slashes))
				continue
			case c == '\'' || c == '"':
				switch quote {
				case 0:
					quote = c
				case c:
					if c == '"' && i+1 < n && line[i+1] == '"' {
						b.WriteByte('"')
						i++
					}
					quote = 0
				default:
					b.WriteByte(c) // the other quote, inside quotes
				}
			case quote == 0 && (c == '*' || c == '?' || c == '['):
				glob = true
				b.WriteByte(c)
			default:
				b.WriteByte(c)
			}
			i++
		}
		arg := b.String()
		if glob && len(out) > 0 {
			if m, err := filepath.Glob(arg); err == nil && len(m) > 0 {
				for _, p := range m {
					out = append(out, filepath.ToSlash(p))
				}
				continue
			}
		}
		out = append(out, arg)
	}
}
