package main

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/apstndb/go-lsp-export/protocol"
)

func TestDocumentLinkProtoSources(t *testing.T) {
	root := t.TempDir()
	other := t.TempDir()
	sql := "/* 𠮷 */ CREATE PROTO BUNDLE (app.api.Album, app.api.Missing);\n" +
		"ALTER PROTO BUNDLE INSERT (app.api.Album.Track) UPDATE (app.api.Album) DELETE (app.api.Album.Kind);\n" +
		"CREATE TABLE Albums (Id INT64, Info app.api.Album) PRIMARY KEY(Id);\n" +
		"SELECT 'app.api.Album'; -- app.api.Album"
	const proto = `syntax = "proto3";
package app.api;
import "not-present.proto";
// message Missing {}
message Album {
  message Track {}
  enum Kind { UNKNOWN = 0; }
}`
	query := filepath.Join(root, "query.memefish")
	source := filepath.Join(root, "album info.proto")
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(query, sql)
	write(source, proto)
	write(filepath.Join(other, "other.proto"), proto)
	for _, dir := range []string{".tmp", ".worktrees", "node_modules"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0o700); err != nil {
			t.Fatal(err)
		}
		write(filepath.Join(root, dir, "copy.proto"), proto)
	}
	h := NewHandler(slog.Default(), nil)
	init, err := h.Initialize(t.Context(), &protocol.ParamInitialize{
		WorkspaceFoldersInitializeParams: protocol.WorkspaceFoldersInitializeParams{
			WorkspaceFolders: []protocol.WorkspaceFolder{
				{URI: protocol.URI(protocol.URIFromPath(root))},
				{URI: protocol.URI(protocol.URIFromPath(other))},
			},
		},
	})
	if err != nil || init.Capabilities.DocumentLinkProvider == nil {
		t.Fatalf("initialize: %#v, %v", init, err)
	}
	if snapshot := h.documentSnapshot(query); snapshot == nil || snapshot.parseErr != nil {
		t.Fatalf("invalid SQL fixture: %#v", snapshot)
	}
	if len(h.documents) != 1 {
		t.Fatal("proto files indexed as SQL")
	}
	params := &protocol.DocumentLinkParams{TextDocument: protocol.TextDocumentIdentifier{URI: protocol.URIFromPath(query)}}
	check := func(target string, names ...string) {
		t.Helper()
		links, err := h.DocumentLink(t.Context(), params)
		if err != nil || len(links) != len(names) {
			t.Fatalf("links = %#v, %v, want %v", links, err, names)
		}
		index := newTextIndex(sql)
		offset := 0
		for i, name := range names {
			start := offset + strings.Index(sql[offset:], name)
			offset = start + len(name)
			link := links[i]
			if link.Target == nil || *link.Target != protocol.URI(protocol.URIFromPath(target)) ||
				link.Range != index.rangeByByteOffsets(start, offset) {
				t.Fatalf("link %d for %s = %#v", i, name, link)
			}
		}
	}
	names := []string{"app.api.Album", "app.api.Album.Track", "app.api.Album", "app.api.Album.Kind", "app.api.Album"}
	check(source, names...)
	duplicate := filepath.Join(root, "duplicate.proto")
	write(duplicate, proto)
	notify := func(path string, kind protocol.FileChangeType) {
		t.Helper()
		if err := h.DidChangeWatchedFiles(t.Context(), &protocol.DidChangeWatchedFilesParams{
			Changes: []protocol.FileEvent{{URI: protocol.URIFromPath(path), Type: kind}},
		}); err != nil {
			t.Fatal(err)
		}
	}
	notify(duplicate, protocol.Created)
	check("")
	write(duplicate, "message {")
	notify(duplicate, protocol.Changed)
	check(source, names...)
	notify(source, protocol.Deleted)
	check("")
	write(duplicate, proto)
	notify(duplicate, protocol.Changed)
	check(duplicate, names...)
	h.removeWorkspaceFolder(root)
	if len(h.protoSources) != 1 {
		t.Fatalf("stale proto sources after folder removal: %v", h.protoSources)
	}
}

func TestDocumentLinkIgnoresExternalSources(t *testing.T) {
	root := t.TempDir()
	external := filepath.Join(t.TempDir(), "outside.proto")
	if err := os.WriteFile(external, []byte("package app; message Example {}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, filepath.Join(root, "link.proto")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	h := NewHandler(slog.Default(), nil)
	if err := h.indexWorkspaceFolder(t.Context(), root); err != nil {
		t.Fatal(err)
	}
	h.indexWorkspaceFile(external)
	query := filepath.Join(root, "query.sql")
	h.storeWorkspaceDocument(query, "CREATE PROTO BUNDLE (app.Example)")
	links, err := h.DocumentLink(t.Context(), &protocol.DocumentLinkParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: protocol.URIFromPath(query)},
	})
	if err != nil || len(links) != 0 {
		t.Fatalf("external source links = %#v, %v", links, err)
	}
}
