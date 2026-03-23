#!/usr/bin/env bash
# deploy/minikube-deploy.sh
# Run this from the repo root: bash deploy/minikube-deploy.sh
set -euo pipefail

echo "==> Checking minikube is running..."
minikube status | grep -q "Running" || { echo "Start minikube first: minikube start"; exit 1; }

echo "==> Enabling ingress addon..."
minikube addons enable ingress

echo "==> Waiting for ingress controller to be ready..."
kubectl wait --namespace ingress-nginx \
  --for=condition=ready pod \
  --selector=app.kubernetes.io/component=controller \
  --timeout=90s

echo "==> Pointing Docker at minikube's daemon..."
eval "$(minikube docker-env)"

echo "==> Building images inside minikube..."
docker build -t battleship/gateway:latest      -f cmd/gateway/Dockerfile      .
docker build -t battleship/ai-service:latest   -f cmd/ai-service/Dockerfile   .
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
echo "======================================================"
echo "  Deploy complete!"
echo "======================================================"
echo "  To access the game:"
echo ""
echo "    Browser:                 http://127.0.0.1"
echo ""
# Prime sudo credentials so the background process doesn't need a prompt
echo "  Requesting sudo for minikube tunnel (enter your password):"
sudo -v
# Now launch tunnel in background — sudo cache is valid, no prompt needed
sudo minikube tunnel > /tmp/minikube-tunnel.log 2>&1 &
echo $! | sudo tee /tmp/minikube-tunnel.pid > /dev/null
echo "  Tunnel started (PID: $(cat /tmp/minikube-tunnel.pid))"
echo "  To stop later: sudo kill \$(cat /tmp/minikube-tunnel.pid)"
echo ""

echo "  Checking ingress address..."
ADDR=""
for i in $(seq 1 20); do
  ADDR=$(kubectl get ingress battleship-ingress \
    -o jsonpath='{.status.loadBalancer.ingress[0].ip}' 2>/dev/null || true)
  if [ -n "$ADDR" ]; then
    echo "  Ingress assigned: http://$ADDR"
    break
  fi
  printf "  Waiting for ingress IP (attempt %d/20)...\r" "$i"
  sleep 3
done
if [ -z "$ADDR" ]; then
  echo "  Ingress IP not yet assigned."
  echo "  -> Tunnel log: tail -f /tmp/minikube-tunnel.log"
  echo "  -> Then check: kubectl get ingress battleship-ingress"
fi
echo ""