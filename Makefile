.PHONY: sqlc swagger test test-integration docker-build dev dev-worker

sqlc:
	sqlc generate

swagger:
	go run github.com/swaggo/swag/cmd/swag@latest init -g main.go -d cmd/go-checkout,internal/httpapi --parseInternal -o docs

test:
	go test ./... -short -count=1

test-integration:
	go test -tags=integration -timeout 15m ./internal/httpapi/... -count=1

docker-build:
	docker compose build

# Live reload (install: go install github.com/air-verse/air@latest)
# Run Postgres/Redis/RabbitMQ (e.g. docker compose up postgres redis rabbitmq) and set DATABASE_URL, REDIS_URL, AMQP_URL.
dev:
	air

dev-worker:
	air -c .air.worker.toml
