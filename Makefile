GO ?= $(HOME)/.local/go/bin/go

.PHONY: test test-go test-py test-int build
build:
	$(GO) build ./...
test-go:
	$(GO) test ./...
test-py:
	cd clients/python && uv run pytest -q
test-int:
	uv run --project clients/python pytest tests/integration/ -m integration -v
test: test-go test-py test-int
