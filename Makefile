TOOLS := $(notdir $(wildcard cmd/*))
BINDIR := $(or $(shell go env GOBIN),$(shell go env GOPATH)/bin)
# command name = first line of cmd/<tool>/command, else the tool name
CMDNAME = $$(head -n1 cmd/$$t/command 2>/dev/null | tr -d '[:space:]' | grep . || echo $$t)

.DEFAULT_GOAL := install
.PHONY: install lint build test clean

install: lint build test
	@for t in $(TOOLS); do go build -o $(BINDIR)/$(CMDNAME) ./cmd/$$t || exit 1; done

lint:
	@test -z "$$(gofmt -l .)" || { gofmt -l .; echo "gofmt needed"; exit 1; }
	go vet ./...
	@command -v golangci-lint >/dev/null && golangci-lint run || true

build:
	@mkdir -p bin
	@for t in $(TOOLS); do go build -o bin/$(CMDNAME) ./cmd/$$t || exit 1; done

test:
	go test ./...

clean:
	rm -rf bin
