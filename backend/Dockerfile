# syntax=docker/dockerfile:1

# ---- Stage 1: Build ----
FROM golang:1.27-alpine AS builder

RUN apk add --no-cache git ca-certificates

WORKDIR /app

# Copy go mod files first for better caching
COPY backend/go.mod backend/go.sum ./
RUN go mod download

# Copy source code
COPY backend/ .

# Build both binaries
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/server ./cmd/server/ && \
    go build -o /out/wardrobe ./cmd/wardrobe/

# ---- Stage 2: Runtime ----
FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata

WORKDIR /app

# Copy binaries from builder
COPY --from=builder /out/server /app/server
COPY --from=builder /out/wardrobe /app/wardrobe

# Create non-root user
RUN addgroup -g 1000 wardrobe && \
    adduser -u 1000 -G wardrobe -s /sbin/nologin wardrobe

# Create directories for photos and migrations
RUN mkdir -p /photos /migrations && \
    chown -R wardrobe:wardrobe /app /photos /migrations

USER wardrobe

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD ["/app/server", "healthcheck"]

ENTRYPOINT ["/app/server"]
CMD ["server"]
