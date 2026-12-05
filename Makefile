APP := syskit
BIN := bin/$(APP)
GUI := bin/$(APP)-gui
MYGO_CONFIG := cmd/syskit-gui/mygo.json
VERSION := $(shell sed -n 's/.*"version": *"\([^"]*\)".*/\1/p' $(MYGO_CONFIG) 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: tidy fmt test test-race vet check build gui run-gui \
	build-windows build-linux build-macos build-all package clean

tidy:
	go mod tidy

fmt:
	gofmt -w cmd internal

test:
	go test -timeout 180s ./...

test-race:
	go test -race -timeout 300s ./...

vet:
	go vet ./...

# check is what a change must pass: formatting, vet, and the tests.
check: vet test

build:
	go build -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/syskit

gui:
	go build -ldflags "$(LDFLAGS)" -o $(GUI) ./cmd/syskit-gui

run-gui: gui
	./$(GUI)

build-windows:
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o bin/$(APP)-windows-amd64.exe ./cmd/syskit

build-linux:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o bin/$(APP)-linux-amd64 ./cmd/syskit

build-macos:
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o bin/$(APP)-darwin-arm64 ./cmd/syskit
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o bin/$(APP)-darwin-amd64 ./cmd/syskit

build-all:
	./scripts/build.sh

# package builds the installable desktop app for the platforms asked for,
# for example: make package PLATFORMS=darwin/arm64,darwin/amd64,windows/amd64
PLATFORMS ?= darwin/arm64,darwin/amd64

package:
	./scripts/package.sh $(PLATFORMS)

clean:
	rm -rf bin build dist
