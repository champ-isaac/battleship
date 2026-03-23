# Build context must be repo root:
#   docker build -t battleship/ai-service:latest -f cmd/ai-service/Dockerfile .

# Stage 1: generate gRPC stubs + build binary
FROM golang:1.25-alpine AS builder

RUN apk add --no-cache protobuf protobuf-dev
RUN go install google.golang.org/protobuf/cmd/protoc-gen-go@latest \
 && go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest

WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download

# Generate pb stubs from proto
COPY proto/ proto/
RUN protoc \
    --go_out=. --go_opt=paths=source_relative \
    --go-grpc_out=. --go-grpc_opt=paths=source_relative \
    proto/battleship.proto

# Copy all source needed by ai-service
# (battleship/ pkg is not imported by ai-service but copied for consistency)
COPY cmd/ai-service/ cmd/ai-service/

RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags="-w -s" \
    -o /ai-service \
    ./cmd/ai-service

# Stage 2: use alpine (not scratch) so we get a shell for debugging in minikube
# and a proper /etc/ssl for any future TLS needs.
FROM alpine:3.19
RUN apk add --no-cache ca-certificates
COPY --from=builder /ai-service /ai-service
EXPOSE 50051
ENTRYPOINT ["/ai-service"]
