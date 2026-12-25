package gosql

import "strings"

// noRows are the statements that give no rows; any other is run as a query,
// which only loses the affected row count if it gives none.
var noRows = map[string]bool{
	"INSERT": true, "UPDATE": true, "DELETE": true, "REPLACE": true, "MERGE": true,
	"CREATE": true, "ALTER": true, "DROP": true, "TRUNCATE": true, "RENAME": true, "COMMENT": true,
	"BEGIN": true, "START": true, "COMMIT": true, "END": true, "ROLLBACK": true, "SAVEPOINT": true, "RELEASE": true,
	"SET": true, "USE": true, "LOCK": true, "UNLOCK": true, "GRANT": true, "REVOKE": true,
	"ATTACH": true, "DETACH": true, "LOAD": true, "DO": true, "FLUSH": true, "KILL": true,
}

// WritesRows reports whether verb is a statement that changes rows.
func WritesRows(verb string) bool {
	switch verb {
	case "INSERT", "UPDATE", "DELETE", "REPLACE", "MERGE":
		return true
	}
	return false
}

// ReturnsRows reports whether query's first statement can return rows.
// backslash: a backslash escapes in the database's string literals.
func ReturnsRows(query string, backslash bool) bool {
	verb, returning := Classify(query, backslash)
	return verb != "" && !noRows[verb] || returning
}

// Classify gives the verb of query's first statement in upper case (the main
// statement's for a WITH), and whether it writes rows with a RETURNING clause.
// Comments, string literals and quoted names are not looked into, except
// MySQL's /*! */ comments, which it executes.
func Classify(query string, backslash bool) (verb string, returning bool) {
	depth, with := 0, false
	for i := 0; i < len(query); {
		c := query[i]
		switch {
		case c == '-' && strings.HasPrefix(query[i:], "--"), c == '#' && backslash:
			end := strings.IndexByte(query[i:], '\n')
			if end < 0 {
				return verb, returning
			}
			i += end + 1
		case strings.HasPrefix(query[i:], "/*!") && backslash:
			i += 3
			for i < len(query) && query[i] >= '0' && query[i] <= '9' {
				i++
			}
		case strings.HasPrefix(query[i:], "/*"):
			end := strings.Index(query[i+2:], "*/")
			if end < 0 {
				return verb, returning
			}
			i += end + 4
		case c == '\'' || c == '"' || c == '`':
			i = skipQuoted(query, i, backslash && c != '`')
		case c == '(':
			depth++
			i++
		case c == ')':
			depth--
			i++
		case c == ';' && verb != "":
			return verb, returning
		case wordByte(c):
			start := i
			for i < len(query) && wordByte(query[i]) {
				i++
			}
			// a.returning is a column
			if start > 0 && query[start-1] == '.' {
				continue
			}
			word := strings.ToUpper(query[start:i])
			switch {
			case with:
				if depth == 0 && (word == "SELECT" || word == "TABLE" || word == "VALUES" || WritesRows(word)) {
					verb, with = word, false
				}
			case verb == "":
				verb, with = word, word == "WITH"
				depth = 0 // the query may be in parentheses itself
			case word == "RETURNING" && depth == 0 && WritesRows(verb):
				returning = true
			}
		default:
			i++
		}
	}
	return verb, returning
}

func wordByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '$' || c >= 0x80
}

// skipQuoted is the index after the literal or name starting at i.
func skipQuoted(s string, i int, backslash bool) int {
	q := s[i]
	for i++; i < len(s); i++ {
		switch {
		case s[i] == '\\' && backslash:
			i++
		case s[i] == q:
			if i+1 < len(s) && s[i+1] == q {
				i++
				continue
			}
			return i + 1
		}
	}
	return len(s)
}
