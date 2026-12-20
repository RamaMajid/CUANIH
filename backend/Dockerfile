# syntax=docker/dockerfile:1

FROM golang:1.23-alpine AS builder
WORKDIR /src

COPY go.mod go.sum* ./
RUN if [ -f go.sum ]; then go mod download; fi

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/cuanih-api ./cmd/api

FROM alpine:3.20 AS runner
RUN apk add --no-cache ca-certificates tzdata wget \
    && addgroup -g 1001 -S appgroup \
    && adduser -u 1001 -S appuser -G appgroup

WORKDIR /app
COPY --from=builder --chown=appuser:appgroup /out/cuanih-api /app/cuanih-api

ENV BACKEND_PORT=8080
EXPOSE 8080
USER appuser

HEALTHCHECK --interval=15s --timeout=3s --start-period=5s --retries=3 \
    CMD wget -qO- "http://127.0.0.1:${BACKEND_PORT}/health" >/dev/null 2>&1 || exit 1

ENTRYPOINT ["/app/cuanih-api"]

