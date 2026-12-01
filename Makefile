.PHONY: dev-backend dev-frontend build-web build-go build test test-go test-web vet docker-build docker-up

dev-backend:
	go run ./cmd/wrtpulse

dev-frontend:
	cd web && npm run dev

build-web:
	cd web && npm run build

build-go:
	go build -o bin/wrtpulse ./cmd/wrtpulse

build: build-web build-go

test-go:
	go vet ./...
	go test ./...

test-web:
	cd web && npm run typecheck && npm test

test: test-go test-web

docker-build:
	docker compose -f deploy/docker-compose.yml build

docker-up:
	docker compose -f deploy/docker-compose.yml up --build
