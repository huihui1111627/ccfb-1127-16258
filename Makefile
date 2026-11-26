.PHONY: run acceptance test build fmt

run:
	go run ./cmd/ferryshadow -n=300000 -addr=:8080

acceptance:
	go run ./cmd/acceptance -n=300000 -seed=20261127

test:
	go test ./...

build:
	go build -o bin/ferryshadow ./cmd/ferryshadow
	go build -o bin/acceptance ./cmd/acceptance

fmt:
	gofmt -w cmd internal
