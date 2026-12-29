# Run commands inside the flake's dev shell unless already in one.
ifdef IN_NIX_SHELL
	NIX :=
else
	NIX := nix develop --command
endif

.PHONY: help build test lint fmt clean

help: ## Show available targets
	@grep -E '^[a-z]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-8s %s\n", $$1, $$2}'

build: ## Build bin/owl
	$(NIX) go build -o bin/owl ./cmd/owl

test: ## Run the tests
	$(NIX) go test ./...

lint: ## Run go vet and staticcheck
	$(NIX) go vet ./...
	$(NIX) staticcheck ./...

fmt: ## Format the code
	$(NIX) gofmt -w cmd internal

clean: ## Remove build outputs
	rm -rf bin
