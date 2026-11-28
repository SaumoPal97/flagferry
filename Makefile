.PHONY: help build test coverage lint fmt vet install-hooks e2e demo demo-reset demo-experiment-end demo-down run

help: ## list targets
	@grep -E '^[a-z0-9-]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*## "}; {printf "  %-14s %s\n", $$1, $$2}'

build: ## build ./flagferry
	go build -o flagferry .

test: ## unit tests with the race detector
	go test -race ./...

COVER_PKGS = $(shell go list ./internal/... | grep -v flagsmithtest | paste -sd, -)

coverage: ## unit tests with a coverage report (coverage.out, coverage.html)
	go test -race -covermode=atomic -coverpkg=$(COVER_PKGS) -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out -o coverage.html
	@go tool cover -func=coverage.out | tail -1

lint: ## golangci-lint and every pre-commit hook
	pre-commit run --all-files

fmt: ## format Go code
	golangci-lint fmt ./...

vet:
	go vet ./... && go vet -tags integration ./...

install-hooks: ## install the git hooks (needs pre-commit or prek)
	pre-commit install --hook-type pre-commit --hook-type pre-push

e2e: ## end-to-end against the demo stack (needs Docker)
	scripts/e2e.sh

demo: ## start self-hosted Flagsmith with drifted demo data
	docker compose -f demo/docker-compose.yml up -d
	docker compose -f demo/docker-compose.yml wait seed >/dev/null
	@docker compose -f demo/docker-compose.yml logs --no-log-prefix seed | tail -12

demo-reset: ## put the demo data back into its drifted state
	docker compose -f demo/docker-compose.yml run --rm seed

demo-experiment-end: ## end the demo's experiment and roll its winner out in Production
	docker compose -f demo/docker-compose.yml run --rm --no-deps seed end-experiment

demo-down: ## stop the demo and delete its data
	docker compose -f demo/docker-compose.yml down -v

run: build ## open the TUI against the demo
	set -a; . demo/out/flagferry.env; set +a; ./flagferry
