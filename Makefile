export GOTOOLCHAIN := local
COMPOSE := docker-compose -f deploy/docker-compose.yml -p paperseal
PG_TEST_URL ?= postgres://paperseal:paperseal@localhost:5433/paperseal?sslmode=disable

.PHONY: help deps dev-up dev-down dev-reset run run-fabric test test-integration e2e vet build \
        frontend-vendor fabric-install fabric-up fabric-deploy fabric-enroll fabric-down

help: ## Show targets
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-18s %s\n", $$1, $$2}'

deps: ## Download Go modules
	cd chaincode && go mod download
	cd backend && go mod download

dev-up: ## Start Postgres + MinIO
	$(COMPOSE) up -d
	@echo "Waiting for Postgres..."; until docker exec paperseal_postgres_1 pg_isready -U paperseal >/dev/null 2>&1; do sleep 1; done; echo ready

dev-down: ## Stop Postgres + MinIO (keeps data)
	$(COMPOSE) down

dev-reset: ## Stop and DELETE all dev data
	$(COMPOSE) down -v

run: ## Run the backend with the dev ledger (http://localhost:8080)
	cd backend && PS_MODE=dev go run ./cmd/paperseal

run-fabric: ## Run the backend against the Fabric test network (creates .env secrets once)
	@test -f .env || { printf 'PS_JWT_SECRET=%s\nPS_MASTER_KEY=%s\n' "$$(openssl rand -hex 32)" "$$(openssl rand -hex 32)" > .env; chmod 600 .env; echo "created .env with random secrets"; }
	set -a; . ./.env; set +a; cd backend && PS_MODE=fabric go run ./cmd/paperseal

build: ## Build the backend binary into bin/
	cd backend && go build -o ../bin/paperseal ./cmd/paperseal

test: ## Unit tests (chaincode + crypto + variants)
	cd chaincode && go test ./...
	cd backend && go test ./internal/pcrypto/... ./internal/variant/... ./internal/ledger/...

test-integration: ## API integration tests (needs `make dev-up`)
	cd backend && PS_TEST_DATABASE_URL="$(PG_TEST_URL)" go test -tags integration -count=1 ./internal/api/...

e2e: ## End-to-end demo script against a running backend
	./scripts/e2e-demo.sh

vet: ## go vet both modules
	cd chaincode && go vet ./...
	cd backend && go vet ./... && go vet -tags integration ./...

frontend-vendor: ## Download Alpine.js and Pico CSS into frontend/vendor
	curl -fsSL -o frontend/vendor/alpine.min.js https://cdn.jsdelivr.net/npm/alpinejs@3.14.9/dist/cdn.min.js
	curl -fsSL -o frontend/vendor/pico.min.css https://cdn.jsdelivr.net/npm/@picocss/pico@2.1.1/css/pico.min.css

fabric-install: ## Download Fabric 2.5 binaries, images and samples into ~/fabric-samples
	./network/scripts/install-fabric.sh

fabric-up: ## Start the Fabric test network with CAs and create mychannel
	./network/scripts/up.sh

fabric-deploy: ## Deploy the PaperSeal chaincode
	./network/scripts/deploy-cc.sh

fabric-enroll: ## Register/enroll PaperSeal users with role/pid attributes
	./network/scripts/enroll-users.sh

fabric-down: ## Tear down the Fabric network
	./network/scripts/down.sh
