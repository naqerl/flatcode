.PHONY: vet

run:
	go run .

vet: fmt
	go vet ./...

fmt:
	go fmt ./...

install:
	$(MAKE) -C ./internal/provider/opencode install
	go install honnef.co/go/tools/cmd/staticcheck@v0.6.1
	go mod download
