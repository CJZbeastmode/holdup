# Run `make check` before every PR. Go checks run in Docker if Go isn't installed.
.PHONY: help check go-check py-check fmt up down demo sim scenarios sq1 eval figures

GO_IMAGE ?= golang:1.23
ifeq ($(shell command -v go 2>/dev/null),)
GO_RUN = docker run --rm -v "$(CURDIR)":/src -w /src/go $(GO_IMAGE)
else
GO_RUN = cd go &&
endif

help:
	@echo "make check   lint + tests for Go and Python (run before every PR)"
	@echo "make fmt     format Go and Python code"
	@echo "make up      start 3 nodes + the board in Docker (ports 8081-8084); make down stops them"
	@echo "make demo    live run of spec §4.10 on real nodes; fails if Bob's node doesn't hold"
	@echo "make sim     run simulator sweeps in experiments/ and summarize (EXP=name for one)"
	@echo "make scenarios  build scenarios/*.yaml into build/ (IDS=\"a b\" for some)"
	@echo "make sq1     SQ1 run: SQ1=sq1-pilot (needs OPENROUTER_API_KEY); SCRIPTED=1 for no LLM"
	@echo "make eval    evaluate an SQ1 or live run: RUN=sq1-pilot; EXPORT=1 writes simulator configs"
	@echo "make figures SQ3 main figure + tables from results/sq3-*.csv (run make sim first); SQ1=sq1-pilot for privacy"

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

up:
	docker compose -f deploy/docker-compose.yaml up -d --build
down:
	docker compose -f deploy/docker-compose.yaml down -v

# Spec §4.10 on real nodes (scripted assistants), all five approaches: the owner's
# not_ready spreads, the owner goes offline, the asker's node holds. In 05 the
# shared records look fine, so visible_only and R1 (fooled by copies) go ahead.
demo:
	cd py && uv run python -m privstatus.runner.live ../experiments/live-demo.json \
		--expect refund-flag-clear-01:R4=hold \
		--expect refund-flag-clear-01:wait_owner=wait \
		--expect payouts-endpoint-copying-05:R4=hold \
		--expect payouts-endpoint-copying-05:R1=use \
		--expect payouts-endpoint-copying-05:visible_only=use \
		--expect payouts-endpoint-copying-05:owner_only=wait
# Runs every simulator config (experiments/sq2-*.json and sq3-*.json, or EXP=sq2-copies), then summarizes.
EXP ?= $(basename $(notdir $(wildcard experiments/sq2-*.json experiments/sq3-*.json)))
sim:
	@for e in $(EXP); do $(GO_RUN) go run ./cmd/sim -config ../experiments/$$e.json -out ../results || exit 1; done
	cd py && uv run python -m privstatus.analysis.sim_summary $(addprefix ../results/,$(addsuffix .csv,$(EXP)))

# Builds every scenario (or IDS="refund-flag-clear-01 ...") into build/<id>/.
scenarios:
	cd py && uv run python -m privstatus.scenarios $(IDS)

# SQ1 run with real models, or SCRIPTED=1 without. Which API: the config's model ids (D23).
#   make sq1                              DeepSeek's own API (DEEPSEEK_API_KEY)
#   make sq1 SQ1=sq1-pilot-openrouter     OpenRouter, free Nemotron and Gemma (OPENROUTER_API_KEY)
SQ1 ?= sq1-pilot
sq1:
	cd py && uv run python -m privstatus.runner.sq1 ../experiments/$(SQ1).json $(if $(SCRIPTED),--scripted)

# Evaluates results/$(RUN); EXPORT=1 also writes simulator configs to experiments/.
RUN ?= sq1-pilot
eval:
	cd py && uv run python -m privstatus.eval ../results/$(RUN) $(if $(EXPORT),--export-sim ../experiments)

# SQ3 figure and tables from results/sq3-*.csv; SQ1=<run> adds the privacy column.
figures:
	cd py && uv run python -m privstatus.analysis.sq3 ../results $(if $(SQ1),--sq1 ../results/$(SQ1))
