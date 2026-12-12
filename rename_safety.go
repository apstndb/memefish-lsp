package main

import (
	"strings"

	"github.com/apstndb/go-lsp-export/protocol"
	"github.com/apstndb/gsqlutils"
	"github.com/cloudspannerecosystem/memefish/ast"
	"github.com/cloudspannerecosystem/memefish/token"
)

// Destructive edits require complete binding. This lexical check only rejects
// uncovered occurrences; it never guesses new reference sites from spelling.
func nameOccurrencesCovered(lex *sourceLexer, name string, within protocol.Range, known []protocol.Range) bool {
	covered := make(map[protocol.Range]bool, len(known))
	for _, r := range known {
		covered[r] = true
	}
	for tok, err := range gsqlutils.LexerSeq(lex.Lexer) {
		if err != nil {
			return false
		}
		r := tokenRange(lex, tok.Pos, tok.End)
		if comparePosition(r.Start, within.End) >= 0 {
			break
		}
		if rangeContains(within, r) && tok.Kind == token.TokenIdent && strings.EqualFold(tok.AsString, name) && !covered[r] {
			return false
		}
	}
	return true
}

func (h *Handler) aliasRenameCompleteLocked(path, text string, binding *aliasBinding) bool {
	index := newTextIndex(text)
	var statement ast.Statement
	for _, stmt := range h.parsedMap[path] {
		if rangeContains(nodeRange(index, stmt), binding.declarationRange) {
			statement = stmt
			break
		}
	}
	if statement == nil {
		return false
	}
	var known []protocol.Range
	for _, site := range h.aliasIndexLocked(path, text).sites {
		known = append(known, site.range_)
	}
	// Explicit declarations and simple source relation names are not uses of
	// the range variable. Multipart FROM paths may be implicit UNNEST uses.
	inspectAST(statement, func(node ast.Node) bool {
		var name *ast.Ident
		switch n := node.(type) {
		case *ast.AsAlias:
			name = n.Alias
		case *ast.TableName:
			name = n.Table
		case *ast.PathTableExpr:
			if isSimplePath(n.Path) {
				name = n.Path.Idents[0]
			}
		case *ast.CTE:
			name = n.Name
		}
		if name != nil {
			known = append(known, nodeRange(index, name))
		}
		return true
	})
	return nameOccurrencesCovered(newLexer(path, text), binding.name, nodeRange(index, statement), known)
}

func relationRenameComplete(lex *sourceLexer, target string, sites []tableRefactorSite, ctes cteIndex) bool {
	// The collectors separately reject ambiguous and unsupported relation sites.
	// Only a document with a bound site can use its implicit range variable.
	if len(sites) == 0 {
		return true
	}
	known := make([]protocol.Range, 0, len(sites)+len(ctes.sites))
	for _, site := range sites {
		known = append(known, site.Range)
	}
	// View rename already excludes references bound to a local CTE.
	for _, site := range ctes.sites {
		known = append(known, site.range_)
	}
	return nameOccurrencesCovered(newLexer(lex.File.FilePath, lex.File.Buffer), target,
		lex.index.rangeByByteOffsets(0, len(lex.File.Buffer)), known)
}

func (h *Handler) mayHideRelationLocked(path, target string) bool {
	snapshot := h.documents[path]
	if snapshot == nil || snapshot.parseErr == nil {
		return false
	}
	// Recovery can omit references. Quoted identifiers can also spell the
	// target using escape sequences, so a raw name search alone is insufficient.
	if strings.Contains(snapshot.text, "`") && strings.Contains(snapshot.text, "\\") {
		return true
	}
	for word := range strings.FieldsFuncSeq(snapshot.text, func(r rune) bool {
		return r > 127 || !isIdentChar(byte(r))
	}) {
		if strings.EqualFold(word, target) {
			return true
		}
	}
	return false
}

func (h *Handler) columnRenameCompleteLocked(path, text, name string, declaration protocol.Range, references []protocol.Range) bool {
	index := newTextIndex(text)
	known := append([]protocol.Range{declaration}, references...)
	for _, stmt := range h.parsedMap[path] {
		r := nodeRange(index, stmt)
		if rangeContains(r, declaration) {
			// Consumer columns may be unqualified, implicitly qualified, or
			// propagated through another query. Refuse unknown occurrences.
			return nameOccurrencesCovered(newLexer(path, text), name, r, known)
		}
	}
	return false
}

func (h *Handler) relationRenameCapturesCTELocked(sitesByPath map[string][]tableRefactorSite, newName string) bool {
	for path, sites := range sitesByPath {
		index := newTextIndex(string(h.fileToContentMap[path]))
		for _, stmt := range h.parsedMap[path] {
			changed := false
			for _, site := range sites {
				if rangeContains(nodeRange(index, stmt), site.Range) {
					changed = true
					break
				}
			}
			if !changed {
				continue
			}
			captures := false
			inspectAST(stmt, func(node ast.Node) bool {
				if cte, ok := node.(*ast.CTE); ok && strings.EqualFold(identName(cte.Name), newName) {
					captures = true
				}
				return !captures
			})
			if captures {
				return true
			}
		}
	}
	return false
}
