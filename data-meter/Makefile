# Run "make test" before you open a pull request. It needs only Docker, because this block
# reads things that exist only on Linux.
GO := docker run --rm -v "$(CURDIR):/src:ro" -w /src golang:1.27-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa
.PHONY: test build
test:
	$(GO) sh -c 'test -z "$$(gofmt -l .)" && go vet ./... && go test -cover ./...'
build:
	docker build -t data-meter .
