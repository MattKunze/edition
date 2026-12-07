.PHONY: build site test vet release docker-build up down

build:
	npm --prefix web run build
	CGO_ENABLED=0 go build -tags embed -o edition ./cmd/edition

site:
	go run ./cmd/edition-site

test:
	go test -race ./...
	npm --prefix web test -- --run

vet:
	go vet ./...

release:
	./scripts/build-release.sh

docker-build:
	docker compose build

up:
	docker compose up -d

down:
	docker compose down
