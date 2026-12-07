BINARY := sup
PREFIX ?= $(HOME)/.local
BINDIR := $(PREFIX)/bin
SHAREDIR := $(or $(XDG_DATA_HOME),$(HOME)/.local/share)/sup
CONFIGDIR := $(or $(XDG_CONFIG_HOME),$(HOME)/.config)/sup/tools.d

.DEFAULT_GOAL := help
.PHONY: help build install vet test clean

help: ## Show available targets
	@awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z0-9_-]+:.*## / {printf "  %-12s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

build: ## Build the sup binary into bin/
	go build -o bin/$(BINARY) ./cmd/sup

install: build ## Install binary, shell hooks, and self-registration manifest
	install -d $(BINDIR) $(SHAREDIR) $(CONFIGDIR)
	install -m 0755 bin/$(BINARY) $(BINDIR)/$(BINARY)
	install -m 0644 shell/sup.sh $(SHAREDIR)/sup.sh
	install -m 0644 shell/sup.fish $(SHAREDIR)/sup.fish
	@printf '{\n  "name": "sup",\n  "check": "sup self-update --check",\n  "update": "sup self-update"\n}\n' > $(CONFIGDIR)/sup.json
	@echo "Installed $(BINARY) -> $(BINDIR)/$(BINARY)"

vet: ## Run go vet
	go vet ./...

test: ## Run unit tests
	go test ./...

clean: ## Remove build artifacts
	rm -rf bin dist
