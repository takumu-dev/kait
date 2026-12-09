.PHONY: build test lint up down

build:
	go build -o bin/kait ./cmd/kait

test:
	go test -race -count=1 ./...

lint:
	golangci-lint run ./...

up:
	docker compose up -d --wait

down:
	docker compose down
