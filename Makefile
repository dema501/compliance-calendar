.PHONY: dev dev-auth local-dev generate fmt check test build security-check

AS_OF ?= 2026-10-21
GIT_BRANCH ?= $(shell git rev-parse --abbrev-ref HEAD 2>/dev/null || echo local)
GIT_SHA ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
COMPOSE ?= $(shell command -v container-compose >/dev/null 2>&1 && echo "container-compose" || echo "docker compose")

## Start full stack with Apple container-compose or Docker Compose (Backend :8080 + Reproxy SPA :3000)
dev:
	cd frontend && GIT_BRANCH=$(GIT_BRANCH) GIT_SHA=$(GIT_SHA) bun run build
	@if [ "$(COMPOSE)" = "container-compose" ]; then \
		container system status >/dev/null 2>&1 || container system start; \
		container image delete compliance-calendar-backend:local compliance-calendar-frontend:local >/dev/null 2>&1 || true; \
		container build --dns 1.1.1.1 --dns 8.8.8.8 \
			--build-arg APP_NAME=compliance-calendar \
			--build-arg GIT_BRANCH=$(GIT_BRANCH) \
			--build-arg GIT_SHA=$(GIT_SHA) \
			-t compliance-calendar-backend:local ./backend; \
		container build --dns 1.1.1.1 --dns 8.8.8.8 \
			--build-arg GIT_BRANCH=$(GIT_BRANCH) \
			--build-arg GIT_SHA=$(GIT_SHA) \
			-t compliance-calendar-frontend:local ./frontend; \
		AS_OF=$(AS_OF) GIT_BRANCH=$(GIT_BRANCH) GIT_SHA=$(GIT_SHA) $(COMPOSE) up; \
	else \
		AS_OF=$(AS_OF) GIT_BRANCH=$(GIT_BRANCH) GIT_SHA=$(GIT_SHA) $(COMPOSE) up --build; \
	fi

## Start Backend (:8080) and Frontend Vite dev server (:5173) locally without Docker
local-dev:
	@trap 'kill 0' INT TERM; \
	(cd backend && AS_OF=$(AS_OF) SEED_DIR=../seed HTTP_PORT=8080 go run ./cmd/rest) & \
	(cd frontend && bun start) & \
	wait

## Regenerate Go server/DTOs and TypeScript OpenAPI types from api/openapi.yaml
generate:
	cd backend && go generate ./...
	cd frontend && bun fmt

## Format Go and Frontend/Markdown/YAML files
fmt:
	cd backend && gofmt -s -w .
	cd frontend && bun fmt

## Typecheck and lint Backend (go vet) and Frontend (bun check + bun fmt --check)
check:
	cd backend && go vet ./...
	cd frontend && bun check && bun fmt --check

## Run Backend (go test) and Frontend (bun test) suites
test:
	cd backend && go test -v -race ./...
	cd frontend && bun test

## Build production Backend binary and Frontend static bundle (frontend/dist)
build:
	cd backend && go build -ldflags "-X main.revision=$(GIT_BRANCH)-$(GIT_SHA)" -o rest ./cmd/rest
	cd frontend && GIT_BRANCH=$(GIT_BRANCH) GIT_SHA=$(GIT_SHA) bun run build

## Start full stack with Ory Kratos (headless AuthN) + Ory Keto (ReBAC AuthZ) bootstrapped and enabled
dev-auth:
	cd frontend && GIT_BRANCH=$(GIT_BRANCH) GIT_SHA=$(GIT_SHA) bun run build
	@if [ "$(COMPOSE)" = "container-compose" ]; then \
		container system status >/dev/null 2>&1 || container system start; \
		container image delete compliance-calendar-backend:local compliance-calendar-frontend:local >/dev/null 2>&1 || true; \
		container build --dns 1.1.1.1 --dns 8.8.8.8 \
			--build-arg APP_NAME=compliance-calendar \
			--build-arg GIT_BRANCH=$(GIT_BRANCH) \
			--build-arg GIT_SHA=$(GIT_SHA) \
			-t compliance-calendar-backend:local ./backend; \
		container build --dns 1.1.1.1 --dns 8.8.8.8 \
			--build-arg GIT_BRANCH=$(GIT_BRANCH) \
			--build-arg GIT_SHA=$(GIT_SHA) \
			-t compliance-calendar-frontend:local ./frontend; \
		$(COMPOSE) --profile auth up -d db; \
		$(COMPOSE) --profile auth up kratos-migrate keto-migrate; \
		$(COMPOSE) --profile auth up -d kratos keto; \
		(cd backend && go run ./cmd/orybootstrap); \
		AUTH_KRATOS_PUBLIC_URL=http://kratos:4433 AUTH_KETO_READ_URL=http://keto:4466 AS_OF=$(AS_OF) GIT_BRANCH=$(GIT_BRANCH) GIT_SHA=$(GIT_SHA) $(COMPOSE) --profile auth up kratos keto backend frontend; \
	else \
		$(COMPOSE) --profile auth up -d db; \
		$(COMPOSE) --profile auth up kratos-migrate keto-migrate; \
		$(COMPOSE) --profile auth up -d kratos keto; \
		(cd backend && go run ./cmd/orybootstrap); \
		AUTH_KRATOS_PUBLIC_URL=http://kratos:4433 AUTH_KETO_READ_URL=http://keto:4466 AS_OF=$(AS_OF) GIT_BRANCH=$(GIT_BRANCH) GIT_SHA=$(GIT_SHA) $(COMPOSE) --profile auth up --build kratos keto backend frontend; \
	fi

## Run static security & supply-chain checks (govulncheck, fga model test, bun audit)
security-check:
	@if command -v govulncheck >/dev/null 2>&1; then (cd backend && govulncheck ./...); else echo "govulncheck not installed; skipping"; fi
	@if command -v fga >/dev/null 2>&1; then fga model test --tests deploy/openfga/model.test.yaml; else echo "fga CLI not installed; skipping"; fi
	cd frontend && bun audit
