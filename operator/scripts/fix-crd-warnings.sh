#!/bin/bash
# Скрипт для удаления format: int32/int64 из CRD (убирает warnings)

CRD_FILE="config/crd/bases/mariadb.homelab.io_mariadbrestores.yaml"

echo "Fixing CRD warnings..."

# Удаляем строки с format: int32 и format: int64
sed -i '/format: int32/d' "$CRD_FILE"
sed -i '/format: int64/d' "$CRD_FILE"

echo "✓ CRD fixed: $CRD_FILE"
echo ""
echo "Apply with:"
echo "  kubectl apply -f $CRD_FILE"
