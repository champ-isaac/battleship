## Install protoc-gen-go & protoc-gen0go-grpc

```shell
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest
```

## Generate pb.go file

```shell
protoc --plugin=protoc-gen-go=$(go env GOPATH)/bin/protoc-gen-go -I ./proto --go_out ./proto --go_opt paths=source_relative --go-grpc_out ./proto --go-grpc_opt paths=source_relative ./proto/battleship.proto
```

## Configure prerequisites env

### Versions
We use colima instead of docker desktop.

colima architecture

```shell
Colima CLI
   └─ Lima VM
       └─ Docker / containerd
```

docker desktop architecture

```shell
Docker Desktop App
   └─ Linux VM
       └─ Docker Engine
```

Here is the level structure for minikube, kubernetes and docker

```shell
Kubernetes
  ↳ Minikube
      ↳ Docker driver
          ↳ Docker CLI
              ↳ Colima VM
```

- minikube version: `minikube version: v1.38.1`
- kubernetes CLI version: `Client Version: v1.35.3`
- docker version: 
```shell
Client: Docker Engine - Community
 Version:           29.3.0
 API version:       1.51 (downgraded from 1.54)
 Go version:        go1.26.1
 Git commit:        5927d80c76
 Built:             Thu Mar  5 14:22:32 2026
 OS/Arch:           darwin/amd64
 Context:           colima

Server: Docker Engine - Community
 Engine:
  Version:          28.4.0
  API version:      1.51 (minimum version 1.24)
  Go version:       go1.24.7
  Git commit:       249d679
  Built:            Wed Sep  3 20:57:32 2025
  OS/Arch:          linux/amd64
  Experimental:     false
 containerd:
  Version:          1.7.27
  GitCommit:        05044ec0a9a75232cad458027ca83437aae3f4da
 runc:
  Version:          1.2.5
  GitCommit:        v1.2.5-0-g59923ef
 docker-init:
  Version:          0.19.0
  GitCommit:        de40ad0 
```
### Instructions

#### Configure minikube to use docker driver
`minikube config set driver docker`

Note: If your minikube still using hyperkit driver, please delete the minikube first, `minkube delete`.

Full instructions:

```shell
minikube delete && \
minikube config set driver docker && \
minikube start --kubernetes-version=latest
```

Check minikube status

```shell
docker context show && minikube profile list
```

Expected results
```shell
colima
minikube   docker
```