package main

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/apstndb/go-lsp-export/protocol"

	"github.com/apstndb/memefish-lsp/lspabst"
)

func TestRequestLogsExcludeSQL(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	h := NewHandler(logger, nil)
	h.SetClient(&recordingClient{})
	server := lspabst.New(h, logger)
	doc := protocol.TextDocumentIdentifier{URI: "file:///test.sql"}
	if err := server.DidOpen(t.Context(), &protocol.DidOpenTextDocumentParams{
		TextDocument: protocol.TextDocumentItem{URI: doc.URI, Version: 1, Text: "SELECT 'private_open'"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := server.DidChange(t.Context(), &protocol.DidChangeTextDocumentParams{
		TextDocument:   protocol.VersionedTextDocumentIdentifier{TextDocumentIdentifier: doc, Version: 2},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{{Text: "SELECT 'private_change'"}},
	}); err != nil {
		t.Fatal(err)
	}
	sql := "SELECT 'private_save"
	if err := server.DidSave(t.Context(), &protocol.DidSaveTextDocumentParams{TextDocument: doc, Text: &sql}); err == nil {
		t.Fatal("expected a lexer error")
	}
	if _, err := server.SemanticTokensFull(t.Context(), &protocol.SemanticTokensParams{TextDocument: doc}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(logs.String(), "private_") {
		t.Fatal("SQL text leaked into request logs")
	}
}
