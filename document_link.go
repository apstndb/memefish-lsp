package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/apstndb/go-lsp-export/protocol"
	protoast "github.com/bufbuild/protocompile/ast"
	"github.com/bufbuild/protocompile/parser"
	"github.com/bufbuild/protocompile/reporter"
	"github.com/cloudspannerecosystem/memefish/ast"
)

func (h *Handler) indexProtoSource(path string) {
	h.fileContentMu.Lock()
	defer h.fileContentMu.Unlock()
	root := h.workspaceRootForPathLocked(path)
	if root == "" {
		return
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return
	}
	for _, part := range strings.Split(filepath.Dir(rel), string(filepath.Separator)) {
		if isIgnoredWorkspaceDirectory(part) || part == ".tmp" || part == ".worktrees" {
			return
		}
	}
	// A file event replaces the lazy read, including a previous parse failure.
	h.protoSources[path] = sync.OnceValue(func() []string { return protoNames(root, rel) })
}

func protoNames(root, rel string) []string {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil
	}
	defer dir.Close()
	if info, err := dir.Lstat(rel); err != nil || !info.Mode().IsRegular() {
		return nil
	}
	f, err := dir.Open(rel)
	if err != nil {
		return nil
	}
	defer f.Close()
	// Parsing declarations needs neither protoc nor the file's imports.
	file, err := parser.Parse(rel, f, reporter.NewHandler(nil))
	if err != nil {
		return nil
	}
	var prefix string
	for _, decl := range file.Decls {
		if pkg, ok := decl.(*protoast.PackageNode); ok {
			prefix = string(pkg.Name.AsIdentifier()) + "."
		}
	}
	var names []string
	var collect func(string, protoast.Node)
	collect = func(prefix string, decl protoast.Node) {
		switch n := decl.(type) {
		case *protoast.MessageNode:
			name := prefix + n.Name.Val
			names = append(names, name)
			for _, child := range n.Decls {
				collect(name+".", child)
			}
		case *protoast.EnumNode:
			names = append(names, prefix+n.Name.Val)
		}
	}
	for _, decl := range file.Decls {
		collect(prefix, decl)
	}
	return names
}

func (h *Handler) DocumentLink(ctx context.Context, params *protocol.DocumentLinkParams) ([]protocol.DocumentLink, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	path := params.TextDocument.URI.Path()
	h.fileContentMu.Lock()
	root := h.workspaceRootForPathLocked(path)
	snapshot := h.documents[path]
	h.fileContentMu.Unlock()
	if snapshot == nil || root == "" {
		return nil, nil
	}
	var refs []*ast.NamedType
	inspectASTMany(snapshot.statements, func(node ast.Node) bool {
		typ, ok := node.(*ast.NamedType)
		if !ok || len(typ.Path) == 0 {
			return true
		}
		for _, part := range typ.Path {
			if identName(part) == "" {
				return false
			}
		}
		refs = append(refs, typ)
		return false
	})
	if len(refs) == 0 {
		return nil, nil
	}

	h.fileContentMu.Lock()
	sources := make(map[string]func() []string)
	for source, load := range h.protoSources {
		if h.workspaceRootForPathLocked(source) == root {
			sources[source] = load
		}
	}
	h.fileContentMu.Unlock()

	targets := make(map[string]string)
	for source, load := range sources {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for _, name := range load() {
			if _, exists := targets[name]; exists {
				targets[name] = "" // Ambiguous declarations have no safe target.
			} else {
				targets[name] = source
			}
		}
	}
	var links []protocol.DocumentLink
	for _, ref := range refs {
		name := fullname(ref.Path)
		if target := targets[name]; target != "" {
			uri := protocol.URI(protocol.URIFromPath(target))
			links = append(links, protocol.DocumentLink{
				Range:   nodeRange(snapshot.index, ref),
				Target:  &uri,
				Tooltip: "Open definition of " + name,
			})
		}
	}
	return links, nil
}
