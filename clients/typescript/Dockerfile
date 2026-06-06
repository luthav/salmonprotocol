# syntax=docker/dockerfile:1
# Reference Salmon TypeScript worker image.
FROM node:20-slim

WORKDIR /app
COPY package.json ./
RUN npm install

COPY tsconfig.json ./
COPY src ./src
COPY examples ./examples

ENV SALMON_URL=ws://gateway:8080/salmon
# tsx runs the TypeScript example directly (no separate build step needed).
CMD ["npx", "tsx", "examples/echoWorker.ts"]
