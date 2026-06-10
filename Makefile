# Override with `make GO=/path/to/go` if go is not on your PATH.
GO ?= go

.PHONY: build test test-go test-py test-ts test-int lint fmt
build:
	$(GO) build ./...
test-go:
	$(GO) test ./... -race
test-py:
	cd clients/python && uv run pytest -q
test-ts:
	cd clients/typescript && npm install && npx tsc --noEmit && npx vitest run
test-int:
	uv run --project clients/python pytest tests/integration/ -m integration -v
test: test-go test-py test-int
lint:
	$(GO) vet ./...
	gofmt -l . | (! grep .) || (echo "gofmt: files need formatting" && exit 1)
	cd clients/python && uv run ruff check .
fmt:
	gofmt -w .
	cd clients/python && uv run ruff format .
