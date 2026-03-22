# Stage 1: generate gRPC stubs + build binary
FROM golang:1.25-alpine AS builder

RUN apk add --no-cache protobuf protobuf-dev
RUN go install google.golang.org/protobuf/cmd/protoc-gen-go@latest \
 && go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest

WORKDIR /app
COPY ../../go.mod go.sum ./
RUN go mod download

# Generate pb stubs from proto
COPY ../../proto proto/
RUN protoc \
    --go_out=. --go_opt=paths=source_relative \
    --go-grpc_out=. --go-grpc_opt=paths=source_relative \
    proto/battleship.proto

COPY cmd/ai-service/ cmd/ai-service/
RUN CGO_ENABLED=0 GOOS=linux go build -o /ai-service ./cmd/ai-service

# Stage 2: minimal runtime image
FROM scratch
COPY --from=builder /ai-service /ai-service
EXPOSE 50051
ENTRYPOINT ["/ai-service"]