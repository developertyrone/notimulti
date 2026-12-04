# syntax=docker/dockerfile:1.7

# Stage 1: Frontend build
FROM node:20-alpine AS frontend-builder
WORKDIR /app/frontend

# Copy package files and install dependencies
COPY frontend/package*.json ./
RUN --mount=type=cache,target=/root/.npm npm ci

# Copy frontend source and build
COPY frontend/ ./
RUN npm run build

# Stage 2: Backend build with embedded frontend
FROM golang:1.26-alpine AS backend-builder
WORKDIR /app

# Install build dependencies (CGO required for SQLite)
RUN apk add --no-cache gcc musl-dev

# Copy go mod files and download dependencies
COPY backend/go.mod backend/go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod,id=gomodcache go mod download

# Copy backend source
COPY backend/ ./

# Copy built frontend from previous stage (Vite outDir is /app/backend/cmd/server/dist)
COPY --from=frontend-builder /app/backend/cmd/server/dist ./cmd/server/dist

# Version reported by GET /api/v1/health; override with --build-arg VERSION=v1.2.3
ARG VERSION=dev

# Build backend with optimizations (T072)
# -ldflags="-s -w" strips debug info and symbol table (reduces size ~30%)
# -X main.Version injects the version reported by the health endpoint
RUN --mount=type=cache,target=/go/pkg/mod,id=gomodcache \
    --mount=type=cache,target=/root/.cache/go-build,id=gobuildcache \
    CGO_ENABLED=1 GOOS=linux go build \
    -ldflags="-s -w -X main.Version=${VERSION}" \
    -o server \
    ./cmd/server

# Stage 3: Runtime
FROM alpine:3.18

# Install runtime dependencies (T072)
# ca-certificates: Required for HTTPS connections (Telegram API, SMTP TLS)
# tzdata: Required for correct timestamp handling across timezones
RUN apk add --no-cache ca-certificates tzdata su-exec

# Create non-root user (T073, FR-025)
RUN adduser -D -u 1000 notimulti

# Set working directory
WORKDIR /app

# Copy binary and static assets from builder stage
COPY --from=backend-builder --chown=notimulti:notimulti /app/server .
COPY --from=backend-builder --chown=notimulti:notimulti /app/cmd/server/dist ./cmd/server/dist

# Copy OpenAPI spec for Swagger docs
COPY --chown=notimulti:notimulti specs/002-enhanced-deployment/contracts/openapi.yaml /app/contracts/openapi.yaml

# Create directories for runtime data with correct permissions
RUN mkdir -p /app/data /app/configs /app/contracts

# Copy entrypoint script and allow execution
COPY deploy/entrypoint.sh /entrypoint.sh
RUN chmod +x /entrypoint.sh

# Expose application port
EXPOSE 8080

# Set default environment variables (can be overridden)
ENV PORT=8080 \
    LOG_LEVEL=info \
    CONFIG_DIR=/app/configs \
    DB_PATH=/app/data/notifications.db \
    LOG_RETENTION_DAYS=90

# Health check
HEALTHCHECK --interval=30s --timeout=10s --start-period=10s --retries=3 \
    CMD wget --no-verbose --tries=1 --spider http://localhost:8080/api/v1/health || exit 1

# Use entrypoint to prepare bind mounts then drop privileges
ENTRYPOINT ["/entrypoint.sh"]
