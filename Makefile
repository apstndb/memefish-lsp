HAGANE ?= ../../gostaticanalysis/knife/hagane

build:
	go build ./
gen:
	$(HAGANE) -template lspabst/gen.go.tmpl -o lspabst/gen.go /dev/null github.com/apstndb/go-lsp-export/protocol
	gofmt -w lspabst/gen.go
