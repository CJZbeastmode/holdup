# Run `make check` before every PR. Go checks run in Docker if Go isn't installed.
.PHONY: help check go-check py-check fmt up demo sim scenarios sq1 eval

GO_IMAGE ?= golang:1.23
ifeq ($(shell command -v go 2>/dev/null),)
GO_RUN = docker run --rm -v "$(CURDIR)":/src -w /src/go $(GO_IMAGE)
else
GO_RUN = cd go &&
endif

help:
	@echo "make check   lint + tests for Go and Python (run before every PR)"
	@echo "make fmt     format Go and Python code"
	@echo "make up      start nodes + board (phase 2)"
	@echo "make demo    run the end-to-end example (phase 2)"
	@echo "make sim     run simulator sweeps in experiments/ and summarize (EXP=name for one)"
	@echo "make scenarios  build scenarios/*.yaml into build/ (IDS=\"a b\" for some)"
	@echo "make sq1     SQ1 run: SQ1=sq1-pilot (needs OPENROUTER_API_KEY); SCRIPTED=1 for no LLM"
	@echo "make eval    evaluate an SQ1 run: RUN=sq1-pilot; EXPORT=1 writes simulator configs"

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
# Runs every simulator config in experiments/ (not sq1-*; or EXP=sq2-copies), then summarizes.
EXP ?= $(filter-out sq1-%,$(basename $(notdir $(wildcard experiments/*.json))))
sim:
	@for e in $(EXP); do $(GO_RUN) go run ./cmd/sim -config ../experiments/$$e.json -out ../results || exit 1; done
	cd py && uv run python -m privstatus.analysis.sim_summary $(addprefix ../results/,$(addsuffix .csv,$(EXP)))

# Builds every scenario (or IDS="refund-flag-clear-01 ...") into build/<id>/.
scenarios:
	cd py && uv run python -m privstatus.scenarios $(IDS)

# SQ1 run with real models (needs OPENROUTER_API_KEY in .env), or SCRIPTED=1 without.
SQ1 ?= sq1-pilot
sq1:
	cd py && uv run python -m privstatus.runner.sq1 ../experiments/$(SQ1).json $(if $(SCRIPTED),--scripted)

# Evaluates results/$(RUN); EXPORT=1 also writes simulator configs to experiments/.
RUN ?= sq1-pilot
eval:
	cd py && uv run python -m privstatus.eval ../results/$(RUN) $(if $(EXPORT),--export-sim ../experiments)
