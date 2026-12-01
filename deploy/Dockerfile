# Stage 1: Build React + TypeScript Material Design 3 frontend
FROM node:22-alpine AS web-builder
WORKDIR /src/web
COPY web/package.json web/package-lock.json* ./
RUN npm ci || npm install
COPY web/ ./
RUN npm run build

# Stage 2: Build static Linux Go binary with embedded web/dist
FROM golang:1.24-alpine AS go-builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY web/embed.go ./web/embed.go
COPY --from=web-builder /src/web/dist ./web/dist
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/wrtpulse ./cmd/wrtpulse

# Stage 3: Minimal Linux runtime container
FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata \
    && adduser -D -H -u 10001 wrtpulse \
    && mkdir -p /data \
    && chown wrtpulse:wrtpulse /data

COPY --from=go-builder /out/wrtpulse /usr/local/bin/wrtpulse

ENV WRTPULSE_LISTEN_ADDR=:8080 \
    WRTPULSE_DATA_DIR=/data

VOLUME ["/data"]
EXPOSE 8080

USER wrtpulse
ENTRYPOINT ["/usr/local/bin/wrtpulse"]
