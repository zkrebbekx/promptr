.PHONY: test race fuzz cover vet fmt lint check build

test:
	go test ./...

race:
	go test -race ./...

fuzz:
	go test -run=XXX -fuzz=FuzzInto -fuzztime=30s ./coerce/

cover:
	go test -coverprofile=coverage.txt ./...
	go tool cover -html=coverage.txt -o coverage.html

vet:
	go vet ./...

fmt:
	gofmt -w .

lint: ## Run golangci-lint and the ast-grep rules (both must be installed)
	golangci-lint run
	(cd playground && GOOS=js GOARCH=wasm golangci-lint run)
	ast-grep test --skip-snapshot-tests
	ast-grep scan

check: lint test ## Run every CI check that does not need the network
	go mod tidy -diff
	(cd playground && go mod tidy -diff)
	test -z "$$(gofmt -s -l .)"
	go vet ./...
	(cd playground && GOOS=js GOARCH=wasm go vet ./...)
	go fix -diff ./...
	(cd playground && GOOS=js GOARCH=wasm go fix -diff ./...)

build:
	go build ./...
