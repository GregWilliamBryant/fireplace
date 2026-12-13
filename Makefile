BINARY := bin/fp
PACKAGE := ./cmd/fp

.PHONY: build test vet install clean

build:
	go build -o $(BINARY) $(PACKAGE)

test:
	go test ./...

vet:
	go vet ./...

install:
	go install $(PACKAGE)

clean:
	rm -rf bin
