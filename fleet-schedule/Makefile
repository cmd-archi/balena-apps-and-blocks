# Run "make test" before you open a pull request.
.PHONY: test build
test:
	test -z "$$(gofmt -l .)" && go vet ./... && go test -race -cover ./...
build:
	docker build -t fleet-schedule .
