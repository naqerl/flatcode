.PHONY: all build run vet fmt install clean

# Default target
all: vet build

# Build the binary
build:
	go build -o flatcode .

# Build and run
run: build
	./flatcode

# Run with live reload (requires air: go install github.com/cosmtrek/air@latest)
dev:
	air

# Run tests
test:
	go test ./...

# Run linter
lint: fmt
	go vet ./...
	staticcheck ./...

# Format code
fmt:
	go fmt ./...

# Install dependencies and tools
install:
	$(MAKE) -C ./internal/provider/opencode install
	go install honnef.co/go/tools/cmd/staticcheck@v0.6.1
	go mod download

# Clean build artifacts
clean:
	rm -f flatcode
	rm -rf ./tmp

# Generate API client from OpenAPI spec
gen-client:
	oapi-codegen -generate client,types -package client \
		-import-mapping znkr.io/diff:textdiff \
		internal/provider/opencode/oapispec.json > internal/provider/opencode/client/client.go

# Show help
help:
	@echo "Available targets:"
	@echo "  make build     - Build the binary"
	@echo "  make run       - Build and run"
	@echo "  make dev       - Run with live reload (requires air)"
	@echo "  make test      - Run tests"
	@echo "  make lint      - Run linters"
	@echo "  make fmt       - Format code"
	@echo "  make install   - Install dependencies"
	@echo "  make clean     - Clean build artifacts"
	@echo "  make gen-client - Regenerate API client"
	@echo "  make help      - Show this help"
