BINARY := mini-cleanup

.PHONY: help build run test check clean

help: ## Show available targets
	@grep -E '^[a-z-]+:.*##' $(MAKEFILE_LIST) | awk -F ':.*## ' '{printf "  \033[1m%-8s\033[0m %s\n", $$1, $$2}'

build: ## Build the binary
	go build -o $(BINARY) ./cmd/mini-cleanup

run: build ## Build and run full-disk scan (scope with ARGS="--path ~/dev --min-size 100M")
	./$(BINARY) $(ARGS)

test: ## Run all tests
	go test ./...

check: ## Vet, race-test and gofmt gate (what CI runs)
	go vet ./...
	go test -race ./...
	@test -z "$$(gofmt -l .)" || { echo "gofmt needed on:"; gofmt -l .; exit 1; }

clean: ## Remove build artifacts
	rm -f $(BINARY)
	go clean
