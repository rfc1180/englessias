BINARY := englessias
VERSION ?= 0.8.0
GO ?= go
INSTALL_DIR ?= $(HOME)/.local/bin
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build test test-quick install clean

build:
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $(BINARY) ./cmd/englessias

test-quick:
	$(GO) test ./internal/matcher ./internal/linguistics ./internal/hooks

test:
	$(GO) test -race -v ./...

install: build
	mkdir -p $(INSTALL_DIR)
	cp $(BINARY) $(INSTALL_DIR)/$(BINARY)

clean:
	rm -f $(BINARY)
