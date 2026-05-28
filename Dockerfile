# Build stage
FROM golang:1.26-alpine AS builder

WORKDIR /app

# Install git/build dependencies if needed
RUN apk add --no-cache git

# Copy dependency files
COPY go.mod go.sum ./
RUN go mod download

# Copy source code
COPY . .

# Build the binary
RUN CGO_ENABLED=0 GOOS=linux go build -o exchange ./cmd/exchange/main.go

# Production stage
FROM alpine:3.19

WORKDIR /app

# Copy binary from builder stage
COPY --from=builder /app/exchange .

# Expose ports: REST/WS port
EXPOSE 8080

# Run the exchange
CMD ["./exchange"]
