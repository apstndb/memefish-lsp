package main

import (
	"context"
	"strings"
	"testing"

	"github.com/apstndb/go-lsp-export/protocol"
)

const renameRegressionURI protocol.DocumentURI = "file:///rename.sql"

func renameRegressionDocument(t *testing.T, sql, marker, oldName string) (*Handler, protocol.TextDocumentPositionParams) {
	t.Helper()
	h := newParsedTestHandler(t, renameRegressionURI.Path(), sql)
	h.SetClient(&recordingClient{})
	if err := h.DidOpen(context.Background(), &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{URI: renameRegressionURI, Text: sql, Version: 1}}); err != nil {
		t.Fatal(err)
	}
	start := strings.Index(sql, marker)
	if start < 0 {
		t.Fatalf("missing marker %q", marker)
	}
	return h, protocol.TextDocumentPositionParams{TextDocument: protocol.TextDocumentIdentifier{URI: renameRegressionURI}, Position: newTextIndex(sql).position(start + len(marker) - len(oldName))}
}

func assertUnsafeRenameRefused(t *testing.T, sql, marker, oldName string) {
	t.Helper()
	h, pos := renameRegressionDocument(t, sql, marker, oldName)
	if edit, err := h.Rename(context.Background(), &protocol.RenameParams{TextDocumentPositionParams: pos, NewName: "Renamed"}); edit != nil {
		t.Fatalf("unsafe rename returned edits: %#v, %v", edit, err)
	}
	if prepared, err := h.PrepareRename(context.Background(), &protocol.PrepareRenameParams{TextDocumentPositionParams: pos}); prepared != nil {
		t.Fatalf("unsafe prepareRename: %#v, %v", prepared, err)
	}
	if linked, err := h.LinkedEditingRange(context.Background(), &protocol.LinkedEditingRangeParams{TextDocumentPositionParams: pos}); linked != nil {
		t.Fatalf("unsafe linked editing: %#v, %v", linked, err)
	}
}

func TestRenameRejectsReservedKeywords(t *testing.T) {
	h, pos := renameRegressionDocument(t, "SELECT t.Id FROM T AS t", "AS t", "t")
	for _, name := range []string{"SELECT", "select", "Group", "FROM"} {
		if edit, err := h.Rename(context.Background(), &protocol.RenameParams{TextDocumentPositionParams: pos, NewName: name}); edit != nil || err == nil {
			t.Errorf("Rename(%q) = %#v, %v", name, edit, err)
		}
	}
	if edit, err := h.Rename(context.Background(), &protocol.RenameParams{TextDocumentPositionParams: pos, NewName: "renamed"}); edit == nil || err != nil {
		t.Fatalf("valid name rejected: %#v, %v", edit, err)
	}
}

func TestAliasRenameRefusesUnboundReferences(t *testing.T) {
	for _, sql := range []string{
		"SELECT t.Id FROM T AS t ORDER BY t.Id",
		"SELECT t FROM T AS t",
		"SELECT t.Id FROM T AS t WHERE t IS NOT NULL",
		"SELECT t.Id FROM T AS t, t.Children AS child",
	} {
		t.Run(sql, func(t *testing.T) { assertUnsafeRenameRefused(t, sql, "AS t", "t") })
	}
}

func TestRelationRenameRefusesImplicitRangeVariableUses(t *testing.T) {
	for _, query := range []string{"SELECT T.Id FROM T", "SELECT T FROM T", "SELECT * FROM T WHERE T IS NOT NULL"} {
		t.Run(query, func(t *testing.T) {
			assertUnsafeRenameRefused(t, "CREATE TABLE T (Id INT64) PRIMARY KEY(Id); "+query, "TABLE T", "T")
		})
	}
	assertUnsafeRenameRefused(t, "CREATE VIEW V SQL SECURITY INVOKER AS SELECT 1 AS Id; SELECT V.Id FROM V", "VIEW V", "V")
}

func TestColumnRenameRefusesUnboundConsumers(t *testing.T) {
	for _, sql := range []string{
		"WITH T AS (SELECT 1 AS Old) SELECT Old FROM T",
		"WITH T AS (SELECT 1 AS Old) SELECT T.Old FROM T",
		"SELECT Old FROM (SELECT 1 AS Old) AS t",
		"WITH T AS (SELECT 1 AS Old) SELECT t.Old FROM T AS t ORDER BY t.Old",
		"WITH T AS (SELECT 1 AS Old, 2) SELECT Old FROM T",
		"WITH T AS (SELECT 1 AS Old ORDER BY Old) SELECT Old FROM T",
		"SELECT Old FROM (SELECT 1 AS Old)",
		"CREATE VIEW V SQL SECURITY INVOKER AS SELECT 1 AS Old; SELECT Old FROM V",
	} {
		t.Run(sql, func(t *testing.T) { assertUnsafeRenameRefused(t, sql, "AS Old", "Old") })
	}
}

func TestSelectAliasRenameScope(t *testing.T) {
	assertUnsafeRenameRefused(t, "WITH T AS (SELECT 1 AS Old ORDER BY Old) SELECT Old FROM T", "ORDER BY Old", "Old")
	h, pos := renameRegressionDocument(t, "WITH T AS (SELECT 1 AS Id) SELECT Id AS Old FROM T ORDER BY Old", "AS Old", "Old")
	edit, err := h.Rename(context.Background(), &protocol.RenameParams{TextDocumentPositionParams: pos, NewName: "Renamed"})
	if err != nil || edit == nil || len(edit.Changes[renameRegressionURI]) != 2 {
		t.Fatalf("top-level alias rename = %#v, %v", edit, err)
	}
}

func TestRelationRenameRejectsCTECapture(t *testing.T) {
	for _, ddl := range []string{"CREATE TABLE T (Id INT64) PRIMARY KEY(Id)", "CREATE VIEW T SQL SECURITY INVOKER AS SELECT 1 AS Id"} {
		t.Run(ddl, func(t *testing.T) {
			marker := "TABLE T"
			if strings.Contains(ddl, "VIEW") {
				marker = "VIEW T"
			}
			for _, name := range []string{"U", "u"} {
				h, pos := renameRegressionDocument(t, ddl+"; WITH U AS (SELECT 99 AS Id) SELECT * FROM T", marker, "T")
				if edit, err := h.Rename(context.Background(), &protocol.RenameParams{TextDocumentPositionParams: pos, NewName: name}); edit != nil || err == nil {
					t.Fatalf("capturing rename = %#v, %v", edit, err)
				}
			}
		})
	}
	h, pos := renameRegressionDocument(t, "CREATE TABLE T (Id INT64) PRIMARY KEY(Id); SELECT * FROM T; WITH U AS (SELECT 99 AS Id) SELECT * FROM U", "TABLE T", "T")
	if edit, err := h.Rename(context.Background(), &protocol.RenameParams{TextDocumentPositionParams: pos, NewName: "U"}); edit == nil || err != nil {
		t.Fatalf("independent CTE blocked rename: %#v, %v", edit, err)
	}
}

func TestRelationRenameAcrossDocuments(t *testing.T) {
	for _, ddl := range []string{"CREATE TABLE Accounts (Id INT64) PRIMARY KEY(Id)", "CREATE VIEW Accounts SQL SECURITY INVOKER AS SELECT 1 AS Id"} {
		for _, tc := range []struct {
			other   string
			safe    bool
			invalid bool
		}{
			{"SELECT 1 AS Accounts", true, false},
			{"SELECT Accounts FROM Other", true, false},
			{"SELECT '", true, true},
			{"SELECT AccountsId, '", true, true},
			{"SELECT Accounts.Id FROM Accounts", false, false},
			{"SELECT * FROM `Accounts`", false, false},
			{"SELECT * FROM F(TABLE Accounts)", false, false},
			{"BROKEN Accounts", false, true},
			{"SELECT ' FROM accounts", false, true},
		} {
			t.Run(ddl+"/"+tc.other, func(t *testing.T) {
				h, pos := renameRegressionDocument(t, ddl+"; SELECT * FROM Accounts", "Accounts", "Accounts")
				other := parseDocumentSnapshot("/other.sql", tc.other, 1, 0, documentOriginOpen)
				if !h.installDocumentSnapshot(other) {
					t.Fatal("failed to install second document")
				}
				if tc.invalid != (other.parseErr != nil) {
					t.Fatalf("unexpected parse result: %v", other.parseErr)
				}
				prep, err := h.PrepareRename(t.Context(), &protocol.PrepareRenameParams{TextDocumentPositionParams: pos})
				if err != nil || (prep != nil) != tc.safe {
					t.Errorf("prepare = %#v, %v, want safe=%t", prep, err, tc.safe)
				}
				edit, err := h.Rename(t.Context(), &protocol.RenameParams{TextDocumentPositionParams: pos, NewName: "Customers"})
				if err != nil || (edit != nil) != tc.safe {
					t.Fatalf("rename = %#v, %v, want safe=%t", edit, err, tc.safe)
				}
				if edit != nil && (len(edit.Changes) != 1 || len(edit.Changes[renameRegressionURI]) != 2) {
					t.Fatalf("expected just the declaration and its reference, got %#v", edit)
				}
			})
		}
	}
}
