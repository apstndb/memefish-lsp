package main

import (
	"fmt"
	"log/slog"
	"testing"

	"github.com/apstndb/go-lsp-export/protocol"
)

func TestWorkspaceDiagnosticsTrackDeclarationLocation(t *testing.T) {
	h := NewHandler(slog.Default(), nil)
	const ddl = "CREATE TABLE T (Id INT64) PRIMARY KEY(Id)"
	h.storeWorkspaceDocument("/schema.sql", ddl)
	h.storeWorkspaceDocument("/query.sql", "SELECT t.Missing FROM T AS t")
	query := protocol.TextDocumentIdentifier{URI: "file:///query.sql"}
	first, err := h.Diagnostic(t.Context(), &protocol.DocumentDiagnosticParams{TextDocument: query})
	if err != nil {
		t.Fatal(err)
	}
	id := first.Value.(protocol.FullDocumentDiagnosticReport).ResultID
	params := &protocol.WorkspaceDiagnosticParams{
		PreviousResultIds: []protocol.PreviousResultID{{URI: query.URI, Value: id}},
	}
	report, err := h.DiagnosticWorkspace(t.Context(), params)
	if err != nil {
		t.Fatal(err)
	}
	if unchanged, ok := report.Items[0].Value.(protocol.WorkspaceUnchangedDocumentDiagnosticReport); !ok || unchanged.ResultID != id {
		t.Fatalf("document and workspace results disagree: %#v", report.Items)
	}
	h.storeWorkspaceDocument("/schema.sql", "\n"+ddl)
	report, err = h.DiagnosticWorkspace(t.Context(), params)
	if err != nil {
		t.Fatal(err)
	}
	full, ok := report.Items[0].Value.(protocol.WorkspaceFullDocumentDiagnosticReport)
	if !ok || full.ResultID == id || len(full.Items) != 1 || len(full.Items[0].RelatedInformation) != 1 ||
		full.Items[0].RelatedInformation[0].Location.Range.Start.Line != 1 {
		t.Fatalf("expected updated declaration location, got %#v", report.Items)
	}
}

func BenchmarkWorkspaceDiagnostics(b *testing.B) {
	h := NewHandler(slog.Default(), nil)
	h.storeWorkspaceDocument("/schema.sql", "CREATE TABLE T (Id INT64) PRIMARY KEY(Id)")
	for i := range 100 {
		h.storeWorkspaceDocument(fmt.Sprintf("/q%d.sql", i), "SELECT t.Id, t.Missing FROM T AS t")
	}
	first, err := h.DiagnosticWorkspace(b.Context(), &protocol.WorkspaceDiagnosticParams{})
	if err != nil || len(first.Items) != 101 {
		b.Fatalf("initial workspace report: %v, %v", first, err)
	}
	var previous []protocol.PreviousResultID
	for _, item := range first.Items {
		full := item.Value.(protocol.WorkspaceFullDocumentDiagnosticReport)
		previous = append(previous, protocol.PreviousResultID{URI: full.URI, Value: full.ResultID})
	}
	for _, tc := range []struct {
		name string
		ids  []protocol.PreviousResultID
	}{{"full", nil}, {"unchanged", previous}} {
		b.Run(tc.name, func(b *testing.B) {
			params := &protocol.WorkspaceDiagnosticParams{PreviousResultIds: tc.ids}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := h.DiagnosticWorkspace(b.Context(), params); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
