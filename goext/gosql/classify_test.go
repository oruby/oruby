package gosql

import "testing"

func TestReturnsRows(t *testing.T) {
	for query, want := range map[string]bool{
		"SELECT 1": true, "  select 1": true, "/* app:x */ SELECT 1": true, "-- hi\nSELECT 1": true,
		"(SELECT 1) UNION (SELECT 2)": true, "TABLE u": true, "VALUES (1)": true, "CALL p()": true,
		"EXPLAIN INSERT INTO t VALUES (1)":                   true,
		"INSERT INTO t (n) VALUES (1)\nRETURNING id":         true,
		"UPDATE t SET n = 1 returning\"id\"":                 true,
		"INSERT INTO t (n) VALUES ('is returning now')":      false,
		"INSERT INTO t (n) VALUES ('it''s') -- RETURNING x":  false,
		"INSERT INTO t (`returning`) VALUES (1)":             false,
		"UPDATE t SET a = b.returning":                       false,
		"WITH a AS (SELECT 1) SELECT * FROM a":               true,
		"WITH a AS (SELECT 1) INSERT INTO t SELECT * FROM a": false,
		"CREATE TABLE t AS SELECT 1":                         false,
		"BEGIN":                                              false, "": false, "/* open": false,
	} {
		if got := ReturnsRows(query, false); got != want {
			t.Errorf("ReturnsRows(%q) = %v", query, got)
		}
	}
	for query, want := range map[string]bool{
		`INSERT INTO t VALUES ('it\' RETURNING 1')`: false,
		"/*!50003 SELECT 1 */":                      true,
		"# hi\nSELECT 1":                            true,
	} {
		if got := ReturnsRows(query, true); got != want {
			t.Errorf("MySQL: ReturnsRows(%q) = %v", query, got)
		}
	}
}
