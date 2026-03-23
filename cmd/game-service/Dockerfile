# Build context must be the repo root:
#   docker build -f cmd/game-service/Dockerfile .

FROM golang:1.25-alpine AS builder

RUN apk add --no-cache protobuf protobuf-dev
RUN go install google.golang.org/protobuf/cmd/protoc-gen-go@latest \
 && go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest

WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download

COPY proto/ proto/
RUN protoc \
    --go_out=. --go_opt=paths=source_relative \
    --go-grpc_out=. --go-grpc_opt=paths=source_relative \
    proto/battleship.proto

COPY battleship/ battleship/
COPY cmd/game-service/ cmd/game-service/

RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags="-w -s" \
    -o /game-service \
    ./cmd/game-service

FROM alpine:3.19
RUN apk add --no-cache ca-certificates
COPY --from=builder /game-service /game-service
EXPOSE 9090
ENTRYPOINT ["/game-service"]
