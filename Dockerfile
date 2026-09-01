# syntax=docker/dockerfile:1

FROM golang:1.24-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
ARG TARGETOS=linux
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/ai-go-api ./cmd/api && \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/ai-go-migrate ./cmd/migrate

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata wget && \
    addgroup -S app && adduser -S -G app -h /app app && \
    mkdir -p /app/uploads && chown -R app:app /app

WORKDIR /app
COPY --from=build --chown=app:app /out/ai-go-api /app/ai-go-api
COPY --from=build --chown=app:app /out/ai-go-migrate /app/ai-go-migrate

USER app
EXPOSE 8080
VOLUME ["/app/uploads"]
HEALTHCHECK --interval=10s --timeout=3s --start-period=15s --retries=5 \
    CMD wget -q -O /dev/null "http://127.0.0.1:${HTTP_PORT:-8080}/readyz" || exit 1

ENTRYPOINT ["/app/ai-go-api"]
