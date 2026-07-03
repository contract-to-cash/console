.PHONY: build test vet lint fmt check cover clean

build:
	go build ./...

test:
	go test ./... -race -count=1

vet:
	go vet ./...

fmt:
	@unformatted=$$(gofmt -l .); \
	if [ -n "$$unformatted" ]; then \
		echo "Files not formatted:"; \
		echo "$$unformatted"; \
		exit 1; \
	fi

lint: vet fmt
	golangci-lint run

check: build lint test

cover:
	go test ./... -race -coverprofile=coverage.out
	go tool cover -func=coverage.out | tail -1
	@echo "To view HTML report: go tool cover -html=coverage.out"

clean:
	rm -f coverage.out
	go clean ./...
