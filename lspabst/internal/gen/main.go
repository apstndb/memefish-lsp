// Command gen generates the LSP wrapper from the module's protocol.Server.
package main

import (
	"bytes"
	"fmt"
	"go/format"
	"go/importer"
	"go/token"
	"go/types"
	"io"
	"log"
	"os"
	"os/exec"
	"strings"
	"text/template"
)

type method struct {
	Name, Signature, Arguments, Defaults string
}

// Ask the active Go toolchain for module-aware export data. Importing the
// compiled interface preserves aliases and does not require a source checkout.
func lookup(path string) (io.ReadCloser, error) {
	cmd := exec.Command("go", "list", "-export", "-f", "{{.Export}}", path)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	return os.Open(strings.TrimSpace(string(out)))
}

func main() {
	if err := generate(); err != nil {
		log.Fatal(err)
	}
}

func generate() error {
	pkg, err := importer.ForCompiler(token.NewFileSet(), "gc", lookup).Import("github.com/apstndb/go-lsp-export/protocol")
	if err != nil {
		return err
	}
	obj := pkg.Scope().Lookup("Server")
	if obj == nil {
		return fmt.Errorf("protocol.Server not found")
	}
	server, ok := obj.Type().Underlying().(*types.Interface)
	if !ok || server.NumMethods() == 0 {
		return fmt.Errorf("expected a non-empty protocol.Server interface")
	}
	var methods []method
	for i := range server.NumMethods() {
		fn := server.Method(i)
		sig := fn.Signature()
		var args, defaults []string
		for param := range sig.Params().Variables() {
			args = append(args, param.Name())
		}
		for range sig.Results().Len() {
			defaults = append(defaults, "nil")
		}
		methods = append(methods, method{
			Name:      fn.Name(),
			Signature: strings.TrimPrefix(types.TypeString(sig, (*types.Package).Name), "func"),
			Arguments: strings.Join(args, ", "),
			Defaults:  strings.Join(defaults, ", "),
		})
	}
	tmpl, err := template.ParseFiles("gen.go.tmpl")
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, methods); err != nil {
		return err
	}
	src, err := format.Source(buf.Bytes())
	if err != nil {
		return fmt.Errorf("format wrapper: %w", err)
	}
	return os.WriteFile("gen.go", src, 0o644)
}
