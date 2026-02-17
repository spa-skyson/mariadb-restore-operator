# Быстрый деплой оператора

## Вариант 1: Автоматический деплой (рекомендуется)

```bash
cd /home/spa/devops/k8s/homelab/mariadb-operator/operator

# Сборка, пуш и деплой одной командой
./deploy/build-and-deploy.sh
```

## Вариант 2: Пошаговый деплой

### Шаг 1: Сборка и пуш образа

```bash
cd /home/spa/devops/k8s/homelab/mariadb-operator/operator

# Сборка образа
docker buildx build \
  --platform linux/amd64 \
  -t cr.home.fwz.ru/homelab/operator_mariadb:0.1 \
  .

# Пуш в registry
docker push cr.home.fwz.ru/homelab/operator_mariadb:0.1
```

### Шаг 2: Установка в кластер

```bash
# Установить CRD
kubectl apply -f config/crd/bases/mariadb.fwz.ru_mariadbrestores.yaml

# Установить оператор (namespace, RBAC, deployment)
kubectl apply -f deploy/operator.yaml
```

### Шаг 3: Проверка

```bash
# Проверить pod
kubectl get pods -n mariadb-restore-operator-system

# Проверить логи
kubectl logs -f -n mariadb-restore-operator-system \
  -l control-plane=controller-manager
```

## Создание секретов

```bash
# S3 credentials
kubectl create secret generic s3-credentials \
  --from-literal=access-key-id=YOUR_ACCESS_KEY \
  --from-literal=secret-access-key=YOUR_SECRET_KEY \
  -n mariadb

# MariaDB root password
kubectl create secret generic mariadb-root \
  --from-literal=password=YOUR_PASSWORD \
  -n mariadb

# Replication password (опционально)
kubectl create secret generic replication-credentials \
  --from-literal=password=YOUR_REPLICATION_PASSWORD \
  -n mariadb
```

## Тестовое восстановление

```bash
# Применить пример
kubectl apply -f config/samples/restore-with-replication.yaml

# Мониторинг
kubectl get mariadbrestore -n mariadb -w
```

## Обновление

```bash
# Пересобрать образ с новой версией
docker buildx build \
  --platform linux/amd64 \
  -t cr.home.fwz.ru/homelab/operator_mariadb:0.2 \
  --push \
  .

# Обновить deployment
kubectl set image deployment/mariadb-restore-operator \
  manager=cr.home.fwz.ru/homelab/operator_mariadb:0.2 \
  -n mariadb-restore-operator-system
```

## Удаление

```bash
# Удалить оператор
kubectl delete -f deploy/operator.yaml

# Удалить CRD (удалит все restore ресурсы!)
kubectl delete -f config/crd/bases/mariadb.fwz.ru_mariadbrestores.yaml
```

## Troubleshooting

### Pod не запускается

```bash
kubectl describe pod -n mariadb-restore-operator-system \
  -l control-plane=controller-manager
```

### Проверить доступность образа

```bash
docker pull cr.home.fwz.ru/homelab/operator_mariadb:0.1
```

### Проверить RBAC

```bash
kubectl auth can-i list mariadbrestores.mariadb.fwz.ru \
  --as=system:serviceaccount:mariadb-restore-operator-system:mariadb-restore-operator
```

## Полная документация

- **DEPLOYMENT.md** - Детальная инструкция по деплою
- **QUICKSTART.md** - Примеры использования
- **SAFETY_EXAMPLE.md** - Примеры работы защиты от повторного восстановления
- **BUILD_SUMMARY.md** - Архитектура и сборка
