.PHONY: help dev dev-down dev-logs demo demo-grafana demo-reset demo-seed db-up db-down master-run master-test master-db-test master-lint master-build agent-run agent-test agent-lint agent-build frontend-dev frontend-build frontend-typecheck lint vulncheck docker-master docker-agent docker-frontend

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-20s\033[0m %s\n", $$1, $$2}'

# ─── Local Development ───────────────────────────────────────────────

dev: ## Start all services (docker-compose)
	docker compose up --build -d

dev-down: ## Stop all services
	docker compose down

dev-logs: ## Tail logs for all services
	docker compose logs -f

demo: ## Start everything with sample data (status page on http://localhost:3000)
	docker compose --profile demo up --build -d
	@echo "Demo starting: status page http://localhost:3000, admin http://localhost:3000/admin/login (admin@uptimehub.local / admin123)"

demo-grafana: ## The demo plus Prometheus and Grafana (dashboard on http://localhost:3001)
	METRICS_SERVICES=true docker compose --profile demo --profile monitoring up --build -d
	@echo "Demo starting: Grafana http://localhost:3001, status page http://localhost:3000"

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

master-run: ## Run the master server locally
	cd master && go run cmd/server/main.go

master-test: ## Run master tests
	cd master && go test ./... -v -cover

master-db-test: ## Run master database and API tests (needs DATABASE_URL to a disposable Postgres)
	cd master && go test -tags=integration -p 1 ./internal/database/... ./internal/handlers/... ./internal/services/...

master-lint: ## Lint master code
	cd master && golangci-lint run ./...

master-build: ## Build master binary
	cd master && go build -o bin/server cmd/server/main.go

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

frontend-dev: ## Run frontend dev server
	cd frontend && npm run dev

frontend-build: ## Build frontend for production
	cd frontend && npm run build

frontend-typecheck: ## Type-check the frontend
	cd frontend && npm run typecheck

# ─── Checks ──────────────────────────────────────────────────────────

lint: master-lint agent-lint ## Lint both Go modules (needs golangci-lint v2)

vulncheck: ## Scan Go modules for known vulnerabilities (needs govulncheck)
	cd master && govulncheck ./...
	cd agent && govulncheck ./...

# ─── Docker ──────────────────────────────────────────────────────────

docker-master: ## Build master Docker image
	docker build -t uptimehub-master:latest ./master

docker-agent: ## Build agent Docker image
	docker build -t uptimehub-agent:latest ./agent

docker-frontend: ## Build frontend Docker image
	docker build -t uptimehub-frontend:latest ./frontend
