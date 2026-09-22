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
