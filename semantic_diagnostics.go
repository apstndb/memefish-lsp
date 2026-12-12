package main

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/apstndb/go-lsp-export/protocol"
	"github.com/cloudspannerecosystem/memefish/ast"
)

const (
	unknownColumnDiagnosticCode        = "unknown-column"
	invalidSelectOrdinalDiagnosticCode = "invalid-select-ordinal"
	duplicateCTEDiagnosticCode         = "duplicate-cte"
	duplicateTableAliasDiagnosticCode  = "duplicate-table-alias"
)

// A nil entry means that multiple relations share the same name.
type diagnosticSchema map[string]*diagnosticRelation

type diagnosticRelation struct {
	Kind        string
	URI         protocol.DocumentURI
	Declaration protocol.Range
	ShapeKnown  bool
	Columns     []string
}

func newDiagnosticSchema(snapshots []*documentSnapshot) diagnosticSchema {
	schema := make(diagnosticSchema)
	add := func(name string, relation *diagnosticRelation) {
		key := strings.ToUpper(name)
		if _, exists := schema[key]; exists {
			schema[key] = nil
			return
		}
		schema[key] = relation
	}
	for _, snapshot := range snapshots {
		for _, table := range snapshot.facts.tables {
			entry := &diagnosticRelation{
				Kind:        "Table",
				URI:         protocol.URIFromPath(snapshot.path),
				Declaration: table.name.selectionRange(),
				ShapeKnown:  true,
			}
			for _, column := range table.columns {
				entry.Columns = append(entry.Columns, column.name.string())
			}
			add(table.name.string(), entry)
		}
		for _, view := range snapshot.facts.views {
			entry := &diagnosticRelation{
				Kind:        "View",
				URI:         protocol.URIFromPath(snapshot.path),
				Declaration: view.name.selectionRange(),
				ShapeKnown:  view.shapeKnown,
			}
			for _, column := range view.columns {
				entry.Columns = append(entry.Columns, column.name.string())
			}
			add(view.name.string(), entry)
		}
	}
	return schema
}

func (schema diagnosticSchema) fingerprint() [sha256.Size]byte {
	// Only JSON-safe fields are stored. JSON sorts the map keys.
	// Include declaration locations because diagnostics
	// link back to them, but not types: unknown-column checks only use names.
	encoded, _ := json.Marshal(schema)
	return sha256.Sum256(encoded)
}

func diagnosticResultID(snapshot *documentSnapshot, fingerprint [sha256.Size]byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(append([]byte(snapshot.resultID), fingerprint[:]...)))
}

func (schema diagnosticSchema) diagnostics(snapshot *documentSnapshot) []protocol.Diagnostic {
	diagnostics := slices.Clone(snapshot.diagnostics)
	return append(diagnostics, schema.semanticDiagnostics(snapshot)...)
}

func (schema diagnosticSchema) semanticDiagnostics(snapshot *documentSnapshot) []protocol.Diagnostic {
	result := selectOrdinalDiagnostics(snapshot)
	result = append(result, duplicateCTEDiagnostics(snapshot)...)
	result = append(result, duplicateTableAliasDiagnostics(snapshot)...)
	for _, member := range snapshot.aliases.memberSites {
		if snapshot.selectAliases.ambiguousAtPosition(member.range_.Start) {
			continue
		}
		if member.binding.sourceCTE != nil {
			if !member.binding.sourceCTE.shapeKnown {
				continue
			}
			if _, ok := member.binding.sourceCTE.column(member.name); ok {
				continue
			}
			result = append(result, unknownAliasedColumnDiagnostic(
				member,
				"CTE",
				member.binding.sourceCTE.name,
				protocol.URIFromPath(snapshot.path),
				member.binding.sourceCTE.declarationRange,
			))
			continue
		}
		if member.binding.sourceShapeKnown {
			if _, ok := member.binding.derivedColumn(member.name); ok {
				continue
			}
			result = append(result, unknownAliasedColumnDiagnostic(
				member,
				"Derived table",
				member.binding.name,
				protocol.URIFromPath(snapshot.path),
				member.binding.declarationRange,
			))
			continue
		}
		if member.binding.sourceTableName == "" {
			continue
		}
		relation := schema[strings.ToUpper(member.binding.sourceTableName)]
		if relation == nil || !relation.ShapeKnown || slices.ContainsFunc(relation.Columns, func(column string) bool {
			return strings.EqualFold(column, member.name)
		}) {
			continue
		}
		result = append(result, unknownAliasedColumnDiagnostic(
			member, relation.Kind, member.binding.sourceTableName, relation.URI, relation.Declaration,
		))
	}
	slices.SortFunc(result, func(a, b protocol.Diagnostic) int {
		return cmp.Or(
			comparePosition(a.Range.Start, b.Range.Start),
			comparePosition(a.Range.End, b.Range.End),
			strings.Compare(fmt.Sprint(a.Code), fmt.Sprint(b.Code)),
		)
	})
	return result
}

func duplicateTableAliasDiagnostics(snapshot *documentSnapshot) []protocol.Diagnostic {
	var result []protocol.Diagnostic
	for _, binding := range snapshot.aliases.bindings {
		if binding.duplicateOf == nil {
			continue
		}
		result = append(result, protocol.Diagnostic{
			Range:    binding.declarationRange,
			Severity: protocol.SeverityError,
			Code:     duplicateTableAliasDiagnosticCode,
			Source:   "memefish-lsp",
			Message: fmt.Sprintf(
				"Table alias %q is declared more than once in the same SELECT scope.",
				binding.name,
			),
			RelatedInformation: []protocol.DiagnosticRelatedInformation{{
				Location: protocol.Location{
					URI:   protocol.URIFromPath(snapshot.path),
					Range: binding.duplicateOf.declarationRange,
				},
				Message: fmt.Sprintf(
					"Table alias %q was first declared here.",
					binding.duplicateOf.name,
				),
			}},
		})
	}
	return result
}

func duplicateCTEDiagnostics(snapshot *documentSnapshot) []protocol.Diagnostic {
	var result []protocol.Diagnostic
	inspectASTMany(snapshot.statements, func(node ast.Node) bool {
		query, ok := node.(*ast.Query)
		if !ok || query.With == nil {
			return true
		}
		seen := make(map[string]*ast.Ident, len(query.With.CTEs))
		for _, cte := range query.With.CTEs {
			name := identName(cte.Name)
			key := strings.ToUpper(name)
			first := seen[key]
			if first == nil {
				seen[key] = cte.Name
				continue
			}
			result = append(result, protocol.Diagnostic{
				Range:    nodeRange(snapshot.index, cte.Name),
				Severity: protocol.SeverityError,
				Code:     duplicateCTEDiagnosticCode,
				Source:   "memefish-lsp",
				Message:  fmt.Sprintf("CTE %q is declared more than once in the same WITH clause.", name),
				RelatedInformation: []protocol.DiagnosticRelatedInformation{{
					Location: protocol.Location{
						URI:   protocol.URIFromPath(snapshot.path),
						Range: nodeRange(snapshot.index, first),
					},
					Message: fmt.Sprintf("CTE %q was first declared here.", identName(first)),
				}},
			})
		}
		return true
	})
	return result
}

func selectOrdinalDiagnostics(snapshot *documentSnapshot) []protocol.Diagnostic {
	var result []protocol.Diagnostic
	inspectASTMany(snapshot.statements, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.Select:
			if node.GroupBy == nil {
				break
			}
			_, countKnown := extractColumnName(node)
			if !countKnown {
				break
			}
			for _, expr := range node.GroupBy.Exprs {
				if literal, ok := expr.(*ast.IntLiteral); ok {
					if diagnostic, invalid := invalidOrdinalDiagnostic(
						snapshot.index,
						literal,
						"GROUP BY",
						len(node.Results),
					); invalid {
						result = append(result, diagnostic)
					}
				}
			}
		case *ast.Query:
			if node.OrderBy == nil {
				break
			}
			names, countKnown := extractColumnName(node.Query)
			if !countKnown {
				break
			}
			for _, item := range node.OrderBy.Items {
				if literal, ok := item.Expr.(*ast.IntLiteral); ok {
					if diagnostic, invalid := invalidOrdinalDiagnostic(
						snapshot.index,
						literal,
						"ORDER BY",
						len(names),
					); invalid {
						result = append(result, diagnostic)
					}
				}
			}
		}
		return true
	})
	return result
}

func invalidOrdinalDiagnostic(
	index textIndex,
	literal *ast.IntLiteral,
	clause string,
	selectItemCount int,
) (protocol.Diagnostic, bool) {
	ordinal, err := strconv.ParseInt(literal.Value, literal.Base, 64)
	if err == nil && ordinal > 0 && ordinal <= int64(selectItemCount) {
		return protocol.Diagnostic{}, false
	}
	return protocol.Diagnostic{
		Range:    nodeRange(index, literal),
		Severity: protocol.SeverityError,
		Code:     invalidSelectOrdinalDiagnosticCode,
		Source:   "memefish-lsp",
		Message: fmt.Sprintf(
			"%s ordinal %s is outside the select list of %d item(s).",
			clause,
			displaySQL(literal),
			selectItemCount,
		),
	}, true
}

func unknownAliasedColumnDiagnostic(
	member aliasMemberSite,
	kind, sourceName string,
	declarationURI protocol.DocumentURI,
	declarationRange protocol.Range,
) protocol.Diagnostic {
	return protocol.Diagnostic{
		Range:    member.range_,
		Severity: protocol.SeverityError,
		Code:     unknownColumnDiagnosticCode,
		Source:   "memefish-lsp",
		Message: fmt.Sprintf(
			"Column %q does not exist in %s %q.",
			member.name,
			strings.ToLower(kind),
			sourceName,
		),
		RelatedInformation: []protocol.DiagnosticRelatedInformation{{
			Location: protocol.Location{
				URI:   declarationURI,
				Range: declarationRange,
			},
			Message: fmt.Sprintf("%s %q is declared here.", kind, sourceName),
		}},
	}
}

// Snapshots are immutable after installation. Capture once so every result
// in a workspace report uses the same schema, even during concurrent edits.
func (h *Handler) diagnosticSnapshotsLocked() []*documentSnapshot {
	snapshots := make([]*documentSnapshot, 0, len(h.fileToContentMap))
	for path, content := range h.fileToContentMap {
		snapshot := h.documents[path]
		if snapshot == nil {
			snapshot = parseDocumentSnapshot(path, string(content), 0, 0, 0)
		}
		snapshots = append(snapshots, snapshot)
	}
	return snapshots
}
