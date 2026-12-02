.PHONY: build test short race lint golden install speed

VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

build:
	CGO_ENABLED=0 go build -ldflags "-X github.com/zeylos/g9t/cmd.version=$(VERSION)" -o g9t .

install:
	CGO_ENABLED=0 go install -ldflags "-X github.com/zeylos/g9t/cmd.version=$(VERSION)" .

test:
	go test ./...

short:
	go test -short ./...

speed:
	G9T_SPEED=strict go test -count=1 -p 1 -run 'Speed' ./...

race:
	CGO_ENABLED=1 go test -race ./...

lint:
	@test -z "$$(gofmt -l .)" || { gofmt -l .; exit 1; }
	go vet ./...

# -update works only for a package that uses testutil.Golden.
PKG ?= ./...

golden:
	go test $(PKG) -update
