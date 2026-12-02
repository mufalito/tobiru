# syntax=docker/dockerfile:1

FROM golang:alpine AS builder
WORKDIR /src/backend

COPY backend/go.mod backend/go.sum ./
RUN go mod download

COPY backend/ ./
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /out/gateway ./cmd/gateway

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata && adduser -D -u 10001 gateway
WORKDIR /app

COPY --from=builder /out/gateway /app/gateway
COPY frontend/ /app/frontend/

RUN mkdir -p /app/data && chown -R gateway:gateway /app
USER gateway

ENV LISTEN_ADDR=:8080 \
    DATABASE_PATH=/app/data/gateway.db \
    FRONTEND_DIR=/app/frontend

EXPOSE 8080
VOLUME ["/app/data"]

ENTRYPOINT ["/app/gateway"]
