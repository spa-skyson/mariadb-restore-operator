#!/bin/bash
set -e

# Конфигурация
IMAGE="cr.home.fwz.ru/homelab/operator_mariadb:0.1"
OPERATOR_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

echo "=== MariaDB Restore Operator - Build and Deploy ==="
echo ""
echo "Image: $IMAGE"
echo "Directory: $OPERATOR_DIR"
echo ""

# Переход в директорию оператора
cd "$OPERATOR_DIR"

# 1. Генерация манифестов
echo "Step 1: Generating manifests..."
make manifests generate
echo "✓ Manifests generated"
echo ""

# 2. Сборка бинарника (опционально, для локального тестирования)
echo "Step 2: Building binary..."
make build
echo "✓ Binary built"
echo ""

# 3. Сборка Docker образа
echo "Step 3: Building Docker image..."
docker buildx build \
  --platform linux/amd64 \
  -t "$IMAGE" \
  --load \
  .
echo "✓ Docker image built"
echo ""

# 4. Пуш в registry
echo "Step 4: Pushing image to registry..."
docker push "$IMAGE"
echo "✓ Image pushed"
echo ""

# 5. Установка CRD
echo "Step 5: Installing CRDs..."
kubectl apply -f config/crd/bases/mariadb.homelab.io_mariadbrestores.yaml
echo "✓ CRDs installed"
echo ""

# 6. Установка оператора
echo "Step 6: Deploying operator..."
kubectl apply -f deploy/operator.yaml
echo "✓ Operator deployed"
echo ""

# 7. Ожидание готовности
echo "Step 7: Waiting for operator to be ready..."
kubectl wait --for=condition=available --timeout=120s \
  deployment/mariadb-restore-operator \
  -n mariadb-restore-operator-system || true
echo ""

# 8. Проверка статуса
echo "Step 8: Checking status..."
echo ""
kubectl get pods -n mariadb-restore-operator-system
echo ""
kubectl get crd mariadbrestores.mariadb.homelab.io
echo ""

echo "=== Deployment Complete ==="
echo ""
echo "Next steps:"
echo "  1. Create secrets:"
echo "     kubectl create secret generic s3-credentials --from-literal=access-key-id=... --from-literal=secret-access-key=... -n mariadb"
echo "     kubectl create secret generic mariadb-root --from-literal=password=... -n mariadb"
echo ""
echo "  2. Apply sample restore:"
echo "     kubectl apply -f config/samples/restore-with-replication.yaml"
echo ""
echo "  3. Monitor:"
echo "     kubectl get mariadbrestore -n mariadb -w"
echo "     kubectl logs -f -n mariadb-restore-operator-system -l control-plane=controller-manager"
echo ""
