.PHONY: build test vet e2e demo demo-reset demo-down run

build: ## build ./flagferry
	go build -o flagferry .

test: ## unit tests
	go test ./...

vet:
	go vet ./... && go vet -tags integration ./...

e2e: ## end-to-end against the demo stack (needs Docker)
	scripts/e2e.sh

demo: ## start self-hosted Flagsmith with drifted demo data
	docker compose -f demo/docker-compose.yml up -d
	docker compose -f demo/docker-compose.yml wait seed >/dev/null
	@docker compose -f demo/docker-compose.yml logs --no-log-prefix seed | tail -12

demo-reset: ## put the demo data back into its drifted state
	docker compose -f demo/docker-compose.yml run --rm seed

demo-down: ## stop the demo and delete its data
	docker compose -f demo/docker-compose.yml down -v

run: build ## open the TUI against the demo
	set -a; . demo/out/flagferry.env; set +a; ./flagferry
