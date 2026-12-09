VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
LDFLAGS := -s -w -X github.com/wjzhangq/portguards/internal/version.Version=$(VERSION) \
           -X github.com/wjzhangq/portguards/internal/version.Commit=$(COMMIT)

.PHONY: build test web clean

build:
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/portguard-server ./cmd/portguard-server

test:
	go vet ./... && go test -race ./...

web:
	pnpm -C web install --frozen-lockfile && pnpm -C web build

clean:
	rm -rf bin dist
