.PHONY: help check test vuln fmt build run clean

TEST_DB_IMAGE := postgres:16.12-alpine3.22
GOTESTFLAGS ?=
GO_IMAGE := golang:1.26.11-alpine
GOVULNCHECK := golang.org/x/vuln/cmd/govulncheck@v1.10.0

help: ## List targets
	@grep -E '^[a-z]+:.*##' $(MAKEFILE_LIST) | sed 's/:.*##/ -/'

check: ## gofmt check, go vet, tests that need no external service
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi
	go vet ./...
	go vet -tags integration ./...
	go test ./...

test: ## All tests; needs Docker, starts a throwaway PostgreSQL on a free local port
	@set -e; \
	cid=$$(docker run -d -e POSTGRES_PASSWORD=test -p 127.0.0.1::5432 $(TEST_DB_IMAGE)); \
	trap 'docker stop $$cid >/dev/null; docker rm $$cid >/dev/null' EXIT; \
	until docker exec $$cid pg_isready -h 127.0.0.1 -U postgres >/dev/null 2>&1; do sleep 0.5; done; \
	port=$$(docker port $$cid 5432/tcp | head -n1 | sed 's/.*://'); \
	TEST_DATABASE_URL="postgres://postgres:test@127.0.0.1:$$port/postgres" go test -count=1 -tags integration $(GOTESTFLAGS) ./...

vuln: ## govulncheck with the pinned Go toolchain (Docker); non-zero when a reachable vulnerability is found
	docker run --rm -v "$(CURDIR)":/src:ro -w /src $(GO_IMAGE) \
		go run $(GOVULNCHECK) ./...

fmt: ## Format the code
	gofmt -w .

build: ## Build the binary into ./bin
	go build -o bin/app ./cmd/app

run: ## Start the whole system (app + db) in Docker
	docker compose up --build

clean: ## Stop the system and delete its database volume
	docker compose down -v
