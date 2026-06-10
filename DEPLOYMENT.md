# Deployment Guide

How to run the Salmon Gateway and connect workers, using Docker. Covers a one-command demo
stack, building images, production configuration, and TLS/mTLS.

- [Quick demo (docker compose)](#quick-demo-docker-compose)
- [Images](#images)
- [Running the gateway standalone](#running-the-gateway-standalone)
- [Connecting a worker](#connecting-a-worker)
- [Provisioning worker keys](#provisioning-worker-keys)
- [Production configuration](#production-configuration)
- [TLS and mutual TLS](#tls-and-mutual-tls)
- [Health, metrics, and monitoring](#health-metrics-and-monitoring)
- [Kubernetes notes](#kubernetes-notes)
- [Troubleshooting](#troubleshooting)

## Quick demo (docker compose)

The fastest way to see everything working — gateway + a Python worker + a TypeScript worker,
with keys auto-provisioned:

```bash
docker compose up --build
```

This starts four services:

| Service | Role |
|---------|------|
| `keygen` | One-shot init: generates ed25519 seeds + `allowlist.json` into a shared volume |
| `gateway` | The Salmon gateway on `localhost:8080` |
| `worker-python` | Reference Python `echo-py` worker |
| `worker-typescript` | Reference TypeScript `echo-ts` worker |

Then:

- Open **http://localhost:8080/** — the monitor dashboard shows both workers live.
- Point any MCP client at **http://localhost:8080/mcp** — you'll see `echo-py__echo` and
  `echo-ts__echo`.
- Quick check from the host:

  ```bash
  curl -s localhost:8080/api/workers | jq
  curl -s -X POST localhost:8080/debug/dispatch \
    -H 'content-type: application/json' \
    -d '{"alias":"echo-py","tool":"echo","input":{"text":"hi"}}'
  # -> {"echo":"hi"}
  ```

Tear down with `docker compose down -v` (the `-v` also clears the keys volume).

> The compose stack is for **development/demo only** — it auto-generates keys and enables
> `SALMON_DEBUG`. For production, provision your own keys and drop the `keygen` service.

## Images

Two reference images are built from this repo:

- **Gateway** — `Dockerfile` at the repo root. Multi-stage; the runtime is
  `distroless/static:nonroot` (no shell, runs as non-root). Bundles `salmon-gateway` and the
  `salmon-keygen` helper.
- **Workers** — `clients/python/Dockerfile` and `clients/typescript/Dockerfile`.

Build them manually:

```bash
docker build -t salmon/gateway .
docker build -t salmon/worker-python ./clients/python
docker build -t salmon/worker-typescript ./clients/typescript
```

Or pull the prebuilt multi-arch gateway image (published on every release tag):

```bash
docker pull ghcr.io/luthav/salmonprotocol:latest   # or :0.1.0
```

## Running the gateway standalone

```bash
docker run --rm -p 8080:8080 \
  -v "$PWD/workers.allowlist.json:/workers.allowlist.json:ro" \
  -e SALMON_ALLOWLIST=/workers.allowlist.json \
  salmon/gateway
```

The gateway exposes everything on one port (`8080`): `/salmon` (workers), `/mcp` (consumers),
`/` and `/api/workers` and `/metrics` (monitoring), `/healthz`.

## Connecting a worker

A worker needs three things: its `worker_id`, the base64 **seed** of the keypair whose public key
is in the gateway allowlist, and the gateway URL.

Python:

```bash
docker run --rm \
  -e SALMON_ID=wrk_1 -e SALMON_ALIAS=echo-1 \
  -e SALMON_WORKER_KEY="$(cat keys/wrk_1.seed)" \
  -e SALMON_URL=ws://gateway-host:8080/salmon \
  salmon/worker-python
```

TypeScript is identical with `salmon/worker-typescript`. To run *your own* worker, mount your code
and override the command (`uv run python my_worker.py` / `npx tsx myWorker.ts`).

## Provisioning worker keys

`salmon-keygen` (shipped in the gateway image) generates keys.

Single keypair (prints seed then public key):

```bash
docker run --rm salmon/gateway /usr/local/bin/salmon-keygen
# <base64 seed>
# <base64 public key>      <- put this in the allowlist under the worker id
```

Provision several workers into a directory (writes `<id>.seed` files + `allowlist.json`):

```bash
docker run --rm -v "$PWD/keys:/keys" \
  salmon/gateway /usr/local/bin/salmon-keygen -workers "wrk_1 wrk_2" -dir /keys
```

Give each worker its `keys/<id>.seed` (secret) and the gateway `keys/allowlist.json` (public keys).

## Production configuration

The gateway is configured entirely through environment variables (full table in the
[README](README.md#configuration)). For production, at minimum:

```bash
docker run -d --restart=unless-stopped -p 8080:8080 \
  -v /etc/salmon/allowlist.json:/allowlist.json:ro \
  -e SALMON_ALLOWLIST=/allowlist.json \
  -e SALMON_TASK_TIMEOUT=60s \
  -e SALMON_MAX_CONNS=500 \
  -e SALMON_MONITOR_TOKEN="$MONITOR_TOKEN" \
  salmon/gateway
```

- **Do not** set `SALMON_DEBUG` in production (it exposes `/debug/dispatch`).
- The north `/mcp` endpoint and the monitor are unauthenticated by default — put the gateway
  behind a reverse proxy / network policy and gate the monitor with `SALMON_MONITOR_TOKEN`.
- Rotate credentials by updating the allowlist file and sending `SIGHUP`
  (`docker kill -s HUP <container>`); no reconnect needed.
- Use `SALMON_AUTH=jwt` with `SALMON_JWT_SECRETS` for the HMAC-JWT provider instead of pubkeys.

## TLS and mutual TLS

Terminate TLS at the gateway by mounting a cert/key:

```bash
docker run -d -p 8443:8080 \
  -v /etc/salmon:/etc/salmon:ro \
  -e SALMON_ALLOWLIST=/etc/salmon/allowlist.json \
  -e SALMON_TLS_CERT=/etc/salmon/server.crt \
  -e SALMON_TLS_KEY=/etc/salmon/server.key \
  salmon/gateway
```

For **mutual TLS** (require every client/worker to present a cert signed by your CA), also set
`SALMON_CLIENT_CA=/etc/salmon/ca.crt`. Workers then connect with `wss://…` and a client cert.
(Alternatively, terminate TLS at a reverse proxy and run the gateway plain behind it.)

## Health, metrics, and monitoring

- `GET /healthz` → `ok` (liveness/readiness probe).
- `GET /metrics` → Prometheus gauges `salmon_workers`, `salmon_tools` (gate with the monitor token).
- `GET /` → live dashboard; pass `?token=…` if `SALMON_MONITOR_TOKEN` is set.

## Kubernetes notes

- Run the gateway as a `Deployment` + `Service`; use `/healthz` for liveness and readiness probes.
- Store the allowlist / JWT secrets in a `Secret` mounted as a file; trigger reload by rolling the
  pod or sending `SIGHUP`.
- Workers are ordinary `Deployment`s (scale the replicas — each gets a distinct `worker_id`/alias).
  Use a unique alias per replica (e.g. from the pod name) since aliases must be unique.
- Front `/mcp` and the monitor with an Ingress + auth; keep `/salmon` reachable by your workers.

## Troubleshooting

| Symptom | Likely cause |
|---------|--------------|
| Worker exits with `AUTH_FAILED` | Public key in the allowlist doesn't match the worker's seed |
| Worker exits with `ALIAS_TAKEN` | Another worker already registered that alias |
| `VERSION_UNSUPPORTED` on connect | Client speaks a proto version the gateway doesn't (currently v1) |
| Worker never appears in `/api/workers` | Wrong `SALMON_URL`, or it can't reach `/salmon` over the network |
| MCP tool call returns `WORKER_UNAVAILABLE` | The owning worker disconnected between listing and calling |
| Large payloads dropped | Exceeds the 4 MiB WebSocket message limit |
