.PHONY: help dev dev-down dev-logs demo demo-grafana demo-reset demo-seed db-up db-down web master-run master-run-file master-test master-db-test master-lint master-build checks-test checks-lint agent-run agent-test agent-lint agent-build frontend-dev frontend-build frontend-typecheck lint vulncheck docker-master docker-agent

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-20s\033[0m %s\n", $$1, $$2}'

# ─── Local Development ───────────────────────────────────────────────

dev: ## Start all services (docker-compose)
	docker compose up --build -d --remove-orphans

dev-down: ## Stop all services
	docker compose down

dev-logs: ## Tail logs for all services
	docker compose logs -f

demo: ## Start everything with sample data (status page on http://localhost:8080)
	docker compose --profile demo up --build -d --remove-orphans
	@echo "Demo starting: status page http://localhost:8080, admin http://localhost:8080/admin/login (admin@uptimehub.local / admin123)"

demo-grafana: ## The demo plus Prometheus and Grafana (dashboard on http://localhost:3001)
	METRICS_SERVICES=true docker compose --profile demo --profile monitoring up --build -d --remove-orphans
	@echo "Demo starting: Grafana http://localhost:3001, status page http://localhost:8080"

demo-reset: ## Replace all data in the local stack with fresh sample data
	docker compose --profile demo stop demo
	docker compose --profile demo run --rm demo go run ./cmd/demo -reset
	docker compose --profile demo up -d demo

demo-seed: ## Seed sample data into the database from `make db-up` (for `make master-run`)
	cd master && APP_ENV=development go run ./cmd/demo

db-up: ## Start only PostgreSQL
	docker compose up -d postgres

db-down: ## Stop PostgreSQL
	docker compose down postgres

# ─── Master Server ───────────────────────────────────────────────────

web: ## Build the web pages into the master (then `make master-run` serves them)
	cd frontend && npm ci && npm run build
	find master/internal/web/dist -mindepth 1 -not -name README.md -delete
	cp -R frontend/out/. master/internal/web/dist/

master-run: ## Run the master server locally, with the database from `make db-up`
	cd master && APP_ENV=development go run ./cmd/server

master-run-file: ## Run the master server locally with its data in master/uptimehub.db
	cd master && APP_ENV=development DB_DRIVER=sqlite go run ./cmd/server

master-test: ## Run master tests
	cd master && go test ./... -v -cover

master-db-test: ## Run the database and API tests on PostgreSQL (needs DATABASE_URL to a disposable one)
	cd master && go test -p 1 ./internal/database/... ./internal/handlers/... ./internal/services/...

master-lint: ## Lint master code
	cd master && golangci-lint run ./...

master-build: ## Build master binary
	cd master && go build -o bin/server ./cmd/server

# ─── Checks (shared by the master and the agent) ─────────────────────

checks-test: ## Run the tests of the checker and its scheduler
	cd checks && go test ./... -v -cover

checks-lint: ## Lint the shared checks code
	cd checks && golangci-lint run ./...

# ─── Worker Agent ────────────────────────────────────────────────────

agent-run: ## Run the agent locally
	cd agent && go run cmd/agent/main.go

agent-test: ## Run agent tests
	cd agent && go test ./... -v -cover

agent-lint: ## Lint agent code
	cd agent && golangci-lint run ./...

agent-build: ## Build agent binary
	cd agent && go build -o bin/agent cmd/agent/main.go

# ─── Frontend ────────────────────────────────────────────────────────

frontend-dev: ## Run the web pages on :3000 with live reload (next to `make master-run`)
	cd frontend && npm run dev

frontend-build: ## Build the web pages
	cd frontend && npm run build

frontend-typecheck: ## Type-check the frontend
	cd frontend && npm run typecheck

# ─── Checks ──────────────────────────────────────────────────────────

lint: checks-lint master-lint agent-lint ## Lint the Go modules (needs golangci-lint v2)

vulncheck: ## Scan Go modules for known vulnerabilities (needs govulncheck)
	cd checks && govulncheck ./...
	cd master && govulncheck ./...
	cd agent && govulncheck ./...

# ─── Docker ──────────────────────────────────────────────────────────

docker-master: ## Build master Docker image
	docker build -t uptimehub-master:latest -f master/Dockerfile .

docker-agent: ## Build agent Docker image
	docker build -t uptimehub-agent:latest -f agent/Dockerfile .
