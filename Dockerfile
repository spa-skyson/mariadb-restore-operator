# Build the manager binary
FROM golang:1.23 AS builder

WORKDIR /workspace

# Copy the Go Modules manifests
COPY go.mod go.mod
COPY go.sum* go.sum

# Cache deps before building and copying source so that we don't need to re-download as much
# and so that source changes don't invalidate our downloaded layer
RUN go mod download

# Copy the go source
COPY cmd/ cmd/
COPY api/ api/
COPY controllers/ controllers/
COPY pkg/ pkg/
COPY hack/ hack/

# Build
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -a -o manager cmd/main.go

# Use Alpine with mysql-client for database operations
FROM alpine:3.19

WORKDIR /

# Install mysql-client and ca-certificates for S3 TLS
RUN apk add --no-cache \
    mysql-client \
    ca-certificates \
    && addgroup -g 65532 nonroot \
    && adduser -u 65532 -G nonroot -s /bin/sh -D nonroot

COPY --from=builder /workspace/manager .

USER 65532:65532

ENTRYPOINT ["/manager"]
