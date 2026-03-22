#!/usr/bin/env bash
# deploy/minikube-deploy.sh
# Run this from the repo root: bash deploy/minikube-deploy.sh
set -euo pipefail

echo "==> Checking minikube is running..."
minikube status | grep -q "Running" || { echo "Start minikube first: minikube start"; exit 1; }

echo "==> Enabling ingress addon..."
minikube addons enable ingress

echo "==> Pointing Docker at minikube's daemon..."
eval "$(minikube docker-env)"

echo "==> Building images inside minikube..."
docker build -t battleship/gateway:latest     -f cmd/gateway/Dockerfile      .
docker build -t battleship/ai-service:latest  -f cmd/ai-service/Dockerfile   .
docker build -t battleship/game-service:latest -f cmd/game-service/Dockerfile .

echo "==> Applying secrets (edit deploy/battleship-secrets.yaml first!)..."
kubectl apply -f deploy/battleship-secrets.yaml

echo "==> Deploying infra (Redis, Postgres)..."
kubectl apply -f deploy/redis-deployment.yaml
kubectl apply -f deploy/postgres-deployment.yaml

echo "==> Waiting for infra to be ready..."
kubectl rollout status deployment/redis
kubectl rollout status deployment/postgres

echo "==> Deploying services..."
kubectl apply -f deploy/ai-service-deployment.yaml
kubectl apply -f deploy/game-service-deployment.yaml
kubectl apply -f deploy/gateway-deployment.yaml

echo "==> Applying ingress..."
kubectl apply -f deploy/ingress.yaml

echo "==> Waiting for all deployments..."
kubectl rollout status deployment/ai-service
kubectl rollout status deployment/game-service
kubectl rollout status deployment/gateway

echo ""
echo "==> Done! Getting access URL..."
minikube service gateway --url 2>/dev/null || echo "Run: minikube tunnel  (then visit http://localhost:8080)"
