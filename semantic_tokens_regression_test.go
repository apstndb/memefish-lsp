package main

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/apstndb/go-lsp-export/protocol"
)

func TestSemanticTokensStopOnLexerError(t *testing.T) {
	for _, sql := range []string{"SELECT \u3042", "SELECT '", "SELECT 1 !"} {
		t.Run(sql, func(t *testing.T) {
			h := NewHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
			h.fileToContentMap["/test.sql"] = []byte(sql)
			h.tokenTypeMap = map[protocol.SemanticTokenTypes]uint32{protocol.KeywordType: 0, protocol.NumberType: 1}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if _, err := h.SemanticTokensFull(ctx, &protocol.SemanticTokensParams{TextDocument: protocol.TextDocumentIdentifier{URI: "file:///test.sql"}}); err != nil {
				t.Fatalf("lexer error should return partial tokens, not wait for cancellation: %v", err)
			}
		})
	}
}

func TestSemanticTokensDoNotOverlap(t *testing.T) {
	for _, sql := range []string{"SELECT CAST(1 AS ARRAY<INT64>)", "CREATE TABLE T (Id INT64, Value STRING(MAX)) PRIMARY KEY(Id)", "SELECT CAST(1 AS STRUCT<x ARRAY<INT64>>)", "SELECT ABS(1)"} {
		t.Run(sql, func(t *testing.T) {
			h := newParsedTestHandler(t, "/test.sql", sql)
			h.tokenTypeMap = map[protocol.SemanticTokenTypes]uint32{protocol.TypeType: 0, protocol.KeywordType: 1, protocol.NumberType: 2, protocol.FunctionType: 3}
			got, err := h.SemanticTokensFull(context.Background(), &protocol.SemanticTokensParams{TextDocument: protocol.TextDocumentIdentifier{URI: "file:///test.sql"}})
			if err != nil {
				t.Fatal(err)
			}
			var line, col, end uint32
			for i := 0; i < len(got.Data); i += 5 {
				d := got.Data[i : i+5]
				if d[0] != 0 {
					col, end = 0, 0
				}
				line += d[0]
				col += d[1]
				if col < end || d[2] == 0 {
					t.Fatalf("overlapping or empty token at %d:%d: %v", line, col, d)
				}
				end = col + d[2]
			}
		})
	}
}
