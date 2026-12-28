APP := spl
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
REPOSITORY ?= xZz404/SoloPanel
MODULE := github.com/xZz404/SoloPanel
LDFLAGS := -s -w -X $(MODULE)/internal/version.Version=$(VERSION) -X $(MODULE)/internal/version.Repository=$(REPOSITORY)

.PHONY: build test vet fmt check clean

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(APP) ./cmd/spl

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -w cmd internal

check: test vet

clean:
	rm -f $(APP)
	rm -rf dist
