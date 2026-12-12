.PHONY: build gen

build:
	go build ./
gen:
	go generate ./lspabst
