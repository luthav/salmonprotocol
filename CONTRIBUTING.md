# Contributing to Salmon Protocol

Thanks for your interest in improving Salmon! This project values small, well-tested,
focused changes.

## Ground rules

- Be respectful — see the [Code of Conduct](CODE_OF_CONDUCT.md).
- Keep the **Gateway free of business logic**. Routing/orchestration intelligence belongs in
  the consumer, not the gateway. PRs that add matching/orchestration to the gateway will be declined.
- The wire protocol (`pkg/salmonproto` ⇄ `clients/*/protocol`) is a contract: changes must stay
  consistent across Go, Python, and TypeScript, and ideally be backward compatible.

## Getting set up

```bash
# Gateway (Go 1.23+)
go build ./...

# Python client (uv)
cd clients/python && uv sync

# TypeScript client (Node 20+)
cd clients/typescript && npm install
```

## Development workflow

1. **Fork** the repo and create a topic branch: `git checkout -b feat/my-change`.
2. **Write a failing test first** (TDD is the norm here), then implement.
3. Run the full suite and make sure it's green:
   ```bash
   make test
   cd clients/typescript && npx vitest run
   ```
4. Run `go vet ./...` and `gofmt`; keep Python/TS idiomatic.
5. **Commit** using [Conventional Commits](https://www.conventionalcommits.org/)
   (`feat:`, `fix:`, `test:`, `docs:`, `chore:`, `refactor:`…).
6. Open a **pull request** describing the change and linking any issue. Fill in the PR template.

## What makes a good PR

- One logical change per PR.
- Tests that verify behavior (not mocks of behavior).
- Updated docs/README when you add config, endpoints, or features.
- For protocol changes: update Go types **and** both client libraries, plus the spec in `docs/`.

## Adding a new client language

Implement the wire protocol from `docs/superpowers/specs/` and mirror the Python/TS reference
clients. Add at least: protocol types, ed25519 (+ optional JWT) auth, a WebSocket transport, a
Worker with tool registration and the connect/run loop, an example, and unit tests. A
cross-language integration test against the Go gateway is strongly encouraged.

## Reporting bugs / requesting features

Use the GitHub issue templates. Include reproduction steps, expected vs actual behavior, and
versions (Go, Python/Node, OS).
