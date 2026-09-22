package main

import (
	"context"
	"log/slog"
	"testing"

	"github.com/apstndb/go-lsp-export/protocol"
)

func TestClosedStandaloneDocumentCanBeIndexed(t *testing.T) {
	h := NewHandler(slog.Default(), nil)
	h.SetClient(&recordingClient{})
	const uri protocol.DocumentURI = "file:///test.sql"
	if err := h.DidOpen(context.Background(), &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{URI: uri, Version: 1, Text: "SELECT 1"}}); err != nil {
		t.Fatal(err)
	}
	old := h.documentSnapshot(uri.Path())
	if err := h.DidClose(context.Background(), &protocol.DidCloseTextDocumentParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri}}); err != nil {
		t.Fatal(err)
	}
	if _, open := h.openDocumentMap[uri.Path()]; open {
		t.Fatal("closed file still marked open")
	}
	if h.installDocumentSnapshot(old) {
		t.Fatal("stale open snapshot installed after close")
	}
	h.storeWorkspaceDocument(uri.Path(), "SELECT 2")
	if got := h.documentSnapshot(uri.Path()); got == nil || got.text != "SELECT 2" || got.origin != documentOriginWorkspace {
		t.Fatalf("indexed snapshot = %#v", got)
	}
}
