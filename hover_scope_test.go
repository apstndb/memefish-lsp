package main

import (
	"strings"
	"testing"

	"github.com/apstndb/go-lsp-export/protocol"
)

func TestHoverColumnScope(t *testing.T) {
	const schema = "CREATE TABLE A (Id INT64, Other INT64) PRIMARY KEY(Id);" +
		"CREATE TABLE B (Id STRING(MAX)) PRIMARY KEY(Id);" +
		"CREATE VIEW V SQL SECURITY INVOKER AS SELECT 42 AS Id"
	for _, tc := range []struct{ query, want string }{
		{"WITH B AS (SELECT 'str' AS Other) SELECT |Other FROM B", "CTE column** `B.Other`"},
		{"WITH B AS (SELECT 'str' AS Id) SELECT B.|Id FROM B", "CTE column** `B.Id`"},
		{"WITH B AS (SELECT 'str' AS Id) SELECT * FROM |B", ""},
		{"SELECT |Id FROM B", "Id STRING(MAX)"},
		{"SELECT |Id FROM V", "View column** `V.Id`"},
		{"SELECT |Id FROM (SELECT 42 AS Id)", "Derived column** `Id`"},
		{"CREATE TABLE C (|Id BOOL) PRIMARY KEY(Id)", "Id BOOL"},
		{"SELECT * FROM B ORDER BY |Id", "Id STRING(MAX)"},
		{"SELECT 1 AS Other FROM A ORDER BY |Other", ""},
		{"SELECT (SELECT |Id FROM B) FROM A", "Id STRING(MAX)"},
		{"SELECT |Other FROM B", ""},
		{"SELECT |Other FROM Missing", ""},
		{"SELECT x.|Other FROM A", ""},
		{"SELECT 1 AS |Other FROM A", ""},
		{"SELECT |Id FROM A JOIN B ON A.Id = B.Id", ""},
		{"SELECT |Other", ""},
		{"SELECT * FROM B ORDER BY |Other", ""},
	} {
		t.Run(tc.query, func(t *testing.T) {
			offset := strings.IndexByte(tc.query, '|')
			query := strings.Replace(tc.query, "|", "", 1)
			h := newParsedTestHandler(t, "/query.sql", query)
			addParsedTestDocument(t, h, "/schema.sql", schema)
			got, err := h.Hover(t.Context(), &protocol.HoverParams{TextDocumentPositionParams: protocol.TextDocumentPositionParams{
				TextDocument: protocol.TextDocumentIdentifier{URI: "file:///query.sql"},
				Position:     newTextIndex(query).position(offset),
			}})
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" {
				if got != nil {
					t.Fatalf("unexpected hover: %s", got.Contents.Value)
				}
			} else if got == nil || !strings.Contains(got.Contents.Value, tc.want) {
				t.Fatalf("hover = %#v, want %q", got, tc.want)
			}
		})
	}
}
