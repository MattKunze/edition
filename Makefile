.PHONY: build test vet docker-build up down

build:
	npm --prefix web run build
	go build -tags embed -o edition ./cmd/edition

test:
	go test ./...
	npm --prefix web test -- --run

vet:
	go vet ./...

docker-build:
	docker compose build

up:
	docker compose up -d

down:
	docker compose down
