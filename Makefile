.PHONY: vet

run:
	go run .

gen-client:
	oapi-codegen --config config.yaml oapispec.json

vet: fmt
	go vet ./...
	go mod download

fmt:
	go fmt ./...

install:
	go install github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.5.1
	go install honnef.co/go/tools/cmd/staticcheck@v0.6.1
	go mod download
