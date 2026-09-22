package main

import (
	"context"
	"log/slog"
	"testing"

	"github.com/apstndb/go-lsp-export/protocol"
)

func TestIncompleteASTDoesNotPanicDuringRequests(t *testing.T) {
	for _, sql := range []string{
		"CREATE VIEW v SQL SECURITY INVOKER AS SELECT NEW A00{A0} AS x",
		"WITH t AS (SELECT NEW A00{A0} AS x) SELECT * FROM t",
		"SELECT * FROM (SELECT NEW A00{A0} AS x) AS t",
		"SELECT NEW A00{A0} AS x GROUP BY 1",
	} {
		t.Run(sql, func(t *testing.T) {
			h := NewHandler(slog.Default(), nil)
			h.SetClient(&recordingClient{})
			const uri protocol.DocumentURI = "file:///test.sql"
			if err := h.DidOpen(context.Background(), &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{URI: uri, Version: 1, Text: sql}}); err != nil {
				t.Fatal(err)
			}
			if h.documentSnapshot(uri.Path()) == nil {
				t.Fatal("snapshot was not installed")
			}
			if _, err := h.DocumentSymbol(context.Background(), &protocol.DocumentSymbolParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri}}); err != nil {
				t.Fatal(err)
			}
			if _, err := h.InlayHint(context.Background(), &protocol.InlayHintParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri}, Range: protocol.Range{End: protocol.Position{Character: uint32(len(sql))}}}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
