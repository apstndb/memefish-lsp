package main

import "github.com/cloudspannerecosystem/memefish/ast"

// displaySQL is best-effort text for hints and metadata, never an edit source.
// memefish v0.8.1 can return incomplete ASTs with no parse error (e.g. #418).
func displaySQL(node ast.Node) (sql string) {
	defer func() {
		if recover() != nil {
			sql = ""
		}
	}()
	if isNilASTNode(node) {
		return ""
	}
	return node.SQL()
}
