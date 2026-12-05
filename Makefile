VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null)
DATE    ?= $(shell date -u +%Y-%m-%d)
PKG     := github.com/JuanD0958/grimoire/internal/buildinfo
LDFLAGS := -s -w -X $(PKG).Version=$(VERSION) -X $(PKG).Commit=$(COMMIT) -X $(PKG).Date=$(DATE)

.PHONY: build test lint run golden clean

build: ## Build bin/grimoire
	go build -ldflags "$(LDFLAGS)" -o bin/grimoire ./cmd/grimoire

test: ## Run all tests (includes the import-boundary test)
	go test ./...

lint: ## Run golangci-lint
	golangci-lint run ./...

run: build ## Build and start the TUI
	./bin/grimoire

golden: ## Regenerate TUI golden files after an intended layout change
	go test ./internal/tui/ -run Golden -update

clean:
	rm -rf bin dist
