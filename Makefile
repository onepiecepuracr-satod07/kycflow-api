.PHONY: run build lint test

run:
	docker compose up -d postgres redis rabbitmq
	go run ./cmd/api

build:
	go build ./...

lint:
	golangci-lint run

test:
	go test ./...
