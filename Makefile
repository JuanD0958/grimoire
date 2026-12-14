VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null)
DATE    ?= $(shell date -u +%Y-%m-%d)
PKG     := github.com/JuanD0958/grimoire/internal/buildinfo
LDFLAGS := -s -w -X $(PKG).Version=$(VERSION) -X $(PKG).Commit=$(COMMIT) -X $(PKG).Date=$(DATE)

# Where `make install` / `make link` put the binary. Override with
# `make install PREFIX=/usr/local` or `make install BINDIR=~/bin`.
PREFIX ?= $(HOME)/.local
BINDIR ?= $(PREFIX)/bin
# 1 = add BINDIR to your shell startup file if needed, 0 = never, empty = ask.
ADD_TO_PATH ?=
INSTALL := BINDIR="$(BINDIR)" ADD_TO_PATH="$(ADD_TO_PATH)" ./scripts/install.sh

.PHONY: build test lint run golden clean install link path uninstall help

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

install: build ## Build and copy grimoire to $(BINDIR)
	@$(INSTALL) install

link: build ## Build and symlink $(BINDIR)/grimoire to bin/grimoire (for development)
	@$(INSTALL) link

path: ## Add $(BINDIR) to PATH in your shell startup file
	@$(INSTALL) path

uninstall: ## Remove $(BINDIR)/grimoire
	@$(INSTALL) uninstall

clean: ## Remove build output
	rm -rf bin dist

help: ## List targets
	@grep -E '^[a-z]+:.*## ' $(MAKEFILE_LIST) | sed 's|\$$(BINDIR)|$(subst $(HOME),~,$(BINDIR))|g' | awk -F':.*## ' '{printf "  %-10s %s\n", $$1, $$2}'
