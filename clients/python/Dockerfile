# syntax=docker/dockerfile:1
# Reference Salmon Python worker image.
FROM python:3.12-slim
COPY --from=ghcr.io/astral-sh/uv:latest /uv /uvx /bin/

WORKDIR /app
COPY pyproject.toml uv.lock README.md ./
COPY src ./src
RUN uv sync --frozen --no-dev

COPY examples ./examples

ENV SALMON_URL=ws://gateway:8080/salmon
# Override CMD to run your own worker module.
CMD ["uv", "run", "python", "examples/echo_worker.py"]
