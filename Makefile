# Run `make check` before every PR. Go checks run in Docker if Go isn't installed.
.PHONY: help check go-check py-check fmt up demo sim

GO_IMAGE ?= golang:1.23
ifeq ($(shell command -v go 2>/dev/null),)
GO_RUN = docker run --rm -v "$(CURDIR)/go":/src -w /src $(GO_IMAGE)
else
GO_RUN = cd go &&
endif

help:
	@echo "make check   lint + tests for Go and Python (run before every PR)"
	@echo "make fmt     format Go and Python code"
	@echo "make up      start nodes + board (phase 2)"
	@echo "make demo    run the end-to-end example (phase 2)"
	@echo "make sim     run simulator sweeps (phase 1a)"

check: go-check py-check

go-check:
	$(GO_RUN) sh -c 'test -z "$$(gofmt -l .)" || { gofmt -l .; echo "gofmt: files need formatting"; exit 1; }'
	$(GO_RUN) go vet ./...
	$(GO_RUN) go test -race ./...

py-check:
	cd py && uv sync -q && uv run ruff check . && uv run ruff format --check . && uv run pytest -q

fmt:
	$(GO_RUN) gofmt -w .
	cd py && uv run ruff format . && uv run ruff check --fix .

up demo:
	@echo "make $@: not implemented yet (phase 2, see docs/build-order.md)"; exit 1

sim:
	@echo "make sim: not implemented yet (phase 1a, see docs/build-order.md)"; exit 1
