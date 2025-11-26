FROM golang:1.24-alpine AS builder

WORKDIR /build

# Copy go mod files
COPY go.mod go.sum ./
RUN go mod download

# Copy source code
COPY . .

# Build binary
RUN CGO_ENABLED=0 GOOS=linux go build -o db-proxy ./cmd/db-proxy

FROM alpine:latest

# Install ca-certificates for HTTPS
RUN apk --no-cache add ca-certificates

WORKDIR /app

# Copy binary from builder
COPY --from=builder /build/db-proxy .

# Expose ports
EXPOSE 5432 8080

# Run
ENTRYPOINT ["/app/db-proxy"]
# Note: -auth-token must be provided at runtime via environment or command line
