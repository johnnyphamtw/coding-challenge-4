.PHONY: help build build-loadgen web test test-race test-ac test-examples test-web scale loadgen bench audit-clock check-js verify clean

PORT ?= 8080
DATA ?= ./data

help: ## Show available targets
	@grep -E '^[a-zA-Z0-9_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-16s\033[0m %s\n", $$1, $$2}'

build: ## Build CLI engine binary
	go build -o engine ./cmd/engine

build-loadgen: ## Build 1M-order load generator
	go build -o loadgen ./cmd/loadgen

web: ## Start Presentation Web UI (PORT=8080 DATA=./data)
	go run ./cmd/web -port $(PORT) -data $(DATA)

web-vn: ## Start Presentation Web UI with full 63-province Vietnam dataset
	go run ./cmd/web -port $(PORT) -data ./data-vn

test: ## Run all Go tests without cache
	go test -count=1 ./...

test-race: ## Run all Go tests with race detector
	go test -race -count=1 ./...

test-ac: ## Run AC-01..AC-10, dispatch, board, and CLI verification tests
	go test -count=1 -v ./internal/dispatch ./internal/data ./tests -run 'Test(AC|Dispatch|BoardLookup|CLI)'

test-examples: ## Verify all 19 blocks / 22 worked examples (in-process + ./run.sh)
	./test-examples.sh

test-web: ## Run Web UI & trace parity tests with race detector
	go test -race -count=1 -v ./cmd/web ./internal/engine

scale: ## Run 1,000,000-order scale benchmark (AC-09 < 60s)
	./test-scale.sh

loadgen: ## Generate 1,000,000 synthetic orders in load/orders-1m.jsonl
	go run ./cmd/loadgen -n 1000000 -out load/orders-1m.jsonl

bench: ## Run Go micro-benchmarks with memory allocations
	go test -bench=. -benchmem ./tests

audit-clock: ## Verify zero time.Now() calls in CLI engine & core packages
	@if grep -rn "time\.Now" cmd/engine/ internal/data/ internal/dispatch/ internal/models/ internal/normalize/ internal/pricing/ internal/engine/engine.go; then \
		echo "ERROR: time.Now() found in CLI engine!"; exit 1; \
	else \
		echo "OK: zero system-clock calls in CLI engine"; \
	fi

check-js: ## Check Web UI JavaScript syntax (if node is installed)
	@command -v node >/dev/null && node --check cmd/web/static/app.js && echo "OK: JS syntax valid" || echo "Skipped: node not installed"

verify: test-race test-examples audit-clock check-js ## Full pre-demo / pre-commit verification gate

clean: ## Remove built binaries and generated 1M dataset
	rm -f engine loadgen load/orders-1m.jsonl
