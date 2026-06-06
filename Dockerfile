# syntax=docker/dockerfile:1

# ---- build stage ----
FROM golang:1.23-alpine AS build
WORKDIR /src

# Cache modules first.
COPY go.mod go.sum ./
RUN go mod download

# Build the gateway and the keygen helper.
COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /out/salmon-gateway ./cmd/salmon-gateway \
 && CGO_ENABLED=0 go build -ldflags="-s -w" -o /out/salmon-keygen ./cmd/salmon-keygen

# ---- runtime stage ----
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/salmon-gateway /usr/local/bin/salmon-gateway
COPY --from=build /out/salmon-keygen /usr/local/bin/salmon-keygen

EXPOSE 8080
USER nonroot:nonroot
ENV SALMON_ADDR=:8080
ENTRYPOINT ["/usr/local/bin/salmon-gateway"]
