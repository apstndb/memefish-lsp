package main

import "testing"

func TestFormattingRefusesLossyTVFSampling(t *testing.T) {
	for _, sql := range []string{
		"SELECT * FROM FOO() TABLESAMPLE BERNOULLI(10 PERCENT)",
		"WITH t AS (SELECT * FROM FOO() TABLESAMPLE RESERVOIR(10 ROWS)) SELECT * FROM t",
		"CREATE VIEW v SQL SECURITY INVOKER AS SELECT * FROM FOO() TABLESAMPLE BERNOULLI(10 PERCENT)",
	} {
		if got, ok := formatGoogleSQL("test.sql", sql); ok {
			t.Errorf("lossy formatting accepted: %q -> %q", sql, got)
		}
	}
	for _, sql := range []string{"SELECT * FROM FOO()", "SELECT * FROM T TABLESAMPLE BERNOULLI(10 PERCENT)"} {
		if _, ok := formatGoogleSQL("test.sql", sql); !ok {
			t.Errorf("safe formatting rejected: %q", sql)
		}
	}
}
