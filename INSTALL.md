## Install protoc-gen-go & protoc-gen0go-grpc

```shell
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest
```

## Generate pb.go file

```shell
protoc --plugin=protoc-gen-go=$(go env GOPATH)/bin/protoc-gen-go -I ./proto --go_out ./proto --go_opt paths=source_relative --go-grpc_out ./proto --go-grpc_opt paths=source_relative ./proto/battleship.proto
```