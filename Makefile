GO ?= go
CONTRACT_TESTS := -overlay=test/controller/overlay.json
.PHONY: verify test test-race build
verify:
	@test -z "$$($(GO) fmt ./...)"
	$(GO) vet ./...
	$(GO) test $(CONTRACT_TESTS) ./...
	$(GO) build -o bin/storage-autoresize-controller ./cmd/storage-autoresize-controller
test:
	$(GO) test $(CONTRACT_TESTS) ./...
test-race:
	$(GO) test $(CONTRACT_TESTS) -race ./...
build:
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags='-s -w' -o bin/storage-autoresize-controller ./cmd/storage-autoresize-controller
