# Сборка и установка оператора в кластер

## Изменения в Dockerfile

✅ **Обновлен Dockerfile:**
- Go 1.23 вместо 1.21 (соответствует go.mod)
- Базовый образ Alpine вместо distroless (нужен mysql-client)
- Установлен `mysql-client` для быстрого восстановления БД
- Установлены `ca-certificates` для TLS соединений с S3
- Копируется `hack/` директория

**Почему Alpine, а не distroless?**

Оператор использует `RestoreUsingMySQLClient()`, который вызывает команду `mysql`:
```go
// pkg/mariadb/restore.go:269
cmd := exec.CommandContext(ctx, "mysql", ...)
```

Distroless не содержит утилит, поэтому нужен Alpine с mysql-client.

---

## Сборка Docker образа

### Вариант 1: Простая сборка (рекомендуется)

```bash
cd /home/spa/devops/k8s/homelab/mariadb-operator/operator

# Сборка для linux/amd64
docker buildx build \
  --platform linux/amd64 \
  -t cr.home.fwz.ru/homelab/operator_mariadb:0.1 \
  .

# Пуш в registry
docker push cr.home.fwz.ru/homelab/operator_mariadb:0.1
```

### Вариант 2: Сборка и пуш одной командой

```bash
docker buildx build \
  --platform linux/amd64 \
  -t cr.home.fwz.ru/homelab/operator_mariadb:0.1 \
  --push \
  .
```

### Вариант 3: Multi-platform сборка (если нужно)

```bash
docker buildx build \
  --platform linux/amd64,linux/arm64 \
  -t cr.home.fwz.ru/homelab/operator_mariadb:0.1 \
  --push \
  .
```

### Вариант 4: Через Makefile

Обновим Makefile для использования вашего registry:

```bash
# Сборка
IMG=cr.home.fwz.ru/homelab/operator_mariadb:0.1 make docker-build

# Пуш
IMG=cr.home.fwz.ru/homelab/operator_mariadb:0.1 make docker-push
```

---

## Проверка образа

```bash
# Проверка размера
docker images cr.home.fwz.ru/homelab/operator_mariadb:0.1

# Проверка содержимого
docker run --rm cr.home.fwz.ru/homelab/operator_mariadb:0.1 --help

# Проверка наличия mysql клиента
docker run --rm --entrypoint /bin/sh cr.home.fwz.ru/homelab/operator_mariadb:0.1 -c "mysql --version"
```

Ожидаемый вывод:
```
mysql  Ver 8.0.36 for Linux on x86_64 (MySQL Community Server - GPL)
```

---

## Подготовка к установке

### 1. Создание namespace

```bash
kubectl create namespace mariadb-restore-operator-system
```

### 2. Установка CRD

```bash
cd /home/spa/devops/k8s/homelab/mariadb-operator/operator
make install

# Или напрямую
kubectl apply -f config/crd/bases/mariadb.fwz.ru_mariadbrestores.yaml
```

Проверка:
```bash
kubectl get crd mariadbrestores.mariadb.fwz.ru
```

### 3. Создание RBAC

Создайте файл `config/rbac/service_account.yaml`:

```yaml
apiVersion: v1
kind: ServiceAccount
metadata:
  name: mariadb-restore-operator
  namespace: mariadb-restore-operator-system
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: mariadb-restore-operator-role
rules:
- apiGroups:
  - mariadb.fwz.ru
  resources:
  - mariadbrestores
  verbs:
  - create
  - delete
  - get
  - list
  - patch
  - update
  - watch
- apiGroups:
  - mariadb.fwz.ru
  resources:
  - mariadbrestores/status
  verbs:
  - get
  - patch
  - update
- apiGroups:
  - ""
  resources:
  - secrets
  verbs:
  - get
  - list
  - watch
- apiGroups:
  - ""
  resources:
  - events
  verbs:
  - create
  - patch
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: mariadb-restore-operator-rolebinding
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: mariadb-restore-operator-role
subjects:
- kind: ServiceAccount
  name: mariadb-restore-operator
  namespace: mariadb-restore-operator-system
```

Применить:
```bash
kubectl apply -f config/rbac/service_account.yaml
```

### 4. Создание Deployment

Создайте файл `config/manager/deployment.yaml`:

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: mariadb-restore-operator
  namespace: mariadb-restore-operator-system
  labels:
    control-plane: controller-manager
    app: mariadb-restore-operator
spec:
  replicas: 1
  selector:
    matchLabels:
      control-plane: controller-manager
  template:
    metadata:
      labels:
        control-plane: controller-manager
    spec:
      serviceAccountName: mariadb-restore-operator
      containers:
      - name: manager
        image: cr.home.fwz.ru/homelab/operator_mariadb:0.1
        imagePullPolicy: Always
        command:
        - /manager
        args:
        - --leader-elect
        env:
        - name: POD_NAMESPACE
          valueFrom:
            fieldRef:
              fieldPath: metadata.namespace
        resources:
          limits:
            cpu: 500m
            memory: 512Mi
          requests:
            cpu: 100m
            memory: 128Mi
        securityContext:
          allowPrivilegeEscalation: false
          runAsNonRoot: true
          runAsUser: 65532
          capabilities:
            drop:
            - ALL
        livenessProbe:
          httpGet:
            path: /healthz
            port: 8081
          initialDelaySeconds: 15
          periodSeconds: 20
        readinessProbe:
          httpGet:
            path: /readyz
            port: 8081
          initialDelaySeconds: 5
          periodSeconds: 10
      terminationGracePeriodSeconds: 10
```

Применить:
```bash
kubectl apply -f config/manager/deployment.yaml
```

---

## Быстрая установка (все в одном)

Создайте файл `deploy/all-in-one.yaml`:

```yaml
apiVersion: v1
kind: Namespace
metadata:
  name: mariadb-restore-operator-system
---
apiVersion: v1
kind: ServiceAccount
metadata:
  name: mariadb-restore-operator
  namespace: mariadb-restore-operator-system
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: mariadb-restore-operator-role
rules:
- apiGroups:
  - mariadb.fwz.ru
  resources:
  - mariadbrestores
  verbs:
  - create
  - delete
  - get
  - list
  - patch
  - update
  - watch
- apiGroups:
  - mariadb.fwz.ru
  resources:
  - mariadbrestores/status
  verbs:
  - get
  - patch
  - update
- apiGroups:
  - ""
  resources:
  - secrets
  verbs:
  - get
  - list
  - watch
- apiGroups:
  - ""
  resources:
  - events
  verbs:
  - create
  - patch
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: mariadb-restore-operator-rolebinding
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: mariadb-restore-operator-role
subjects:
- kind: ServiceAccount
  name: mariadb-restore-operator
  namespace: mariadb-restore-operator-system
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: mariadb-restore-operator
  namespace: mariadb-restore-operator-system
  labels:
    control-plane: controller-manager
    app: mariadb-restore-operator
spec:
  replicas: 1
  selector:
    matchLabels:
      control-plane: controller-manager
  template:
    metadata:
      labels:
        control-plane: controller-manager
    spec:
      serviceAccountName: mariadb-restore-operator
      containers:
      - name: manager
        image: cr.home.fwz.ru/homelab/operator_mariadb:0.1
        imagePullPolicy: Always
        command:
        - /manager
        args:
        - --leader-elect
        env:
        - name: POD_NAMESPACE
          valueFrom:
            fieldRef:
              fieldPath: metadata.namespace
        resources:
          limits:
            cpu: 500m
            memory: 512Mi
          requests:
            cpu: 100m
            memory: 128Mi
        securityContext:
          allowPrivilegeEscalation: false
          runAsNonRoot: true
          runAsUser: 65532
          capabilities:
            drop:
            - ALL
        livenessProbe:
          httpGet:
            path: /healthz
            port: 8081
          initialDelaySeconds: 15
          periodSeconds: 20
        readinessProbe:
          httpGet:
            path: /readyz
            port: 8081
          initialDelaySeconds: 5
          periodSeconds: 10
      terminationGracePeriodSeconds: 10
```

Установка:
```bash
# Установить CRD
kubectl apply -f config/crd/bases/mariadb.fwz.ru_mariadbrestores.yaml

# Установить оператор
kubectl apply -f deploy/all-in-one.yaml
```

---

## Проверка установки

### 1. Проверка pod

```bash
kubectl get pods -n mariadb-restore-operator-system

# Ожидаемый вывод:
# NAME                                        READY   STATUS    RESTARTS   AGE
# mariadb-restore-operator-xxxxxxxxx-xxxxx    1/1     Running   0          30s
```

### 2. Проверка логов

```bash
kubectl logs -f -n mariadb-restore-operator-system \
  -l control-plane=controller-manager

# Ожидаемый вывод:
# {"level":"info","ts":...,"msg":"starting manager"}
# {"level":"info","ts":...,"msg":"Starting EventSource","controller":"mariadbrestore"}
# {"level":"info","ts":...,"msg":"Starting Controller","controller":"mariadbrestore"}
```

### 3. Проверка CRD

```bash
kubectl get crd | grep mariadb

# Ожидаемый вывод:
# mariadbrestores.mariadb.fwz.ru   2025-10-29T...
```

### 4. Проверка RBAC

```bash
kubectl get clusterrole mariadb-restore-operator-role
kubectl get clusterrolebinding mariadb-restore-operator-rolebinding
```

---

## Тестирование оператора

### 1. Создание секретов

```bash
# S3 credentials
kubectl create secret generic s3-credentials \
  --from-literal=access-key-id=YOUR_ACCESS_KEY \
  --from-literal=secret-access-key=YOUR_SECRET_KEY \
  -n mariadb

# MariaDB root password
kubectl create secret generic mariadb-root \
  --from-literal=password=YOUR_MARIADB_PASSWORD \
  -n mariadb

# Replication password (если используется)
kubectl create secret generic replication-credentials \
  --from-literal=password=YOUR_REPLICATION_PASSWORD \
  -n mariadb
```

### 2. Создание тестового restore

```bash
kubectl apply -f config/samples/restore-with-replication.yaml
```

### 3. Мониторинг

```bash
# Статус restore
kubectl get mariadbrestore -n mariadb -w

# Логи оператора
kubectl logs -f -n mariadb-restore-operator-system \
  -l control-plane=controller-manager

# Детальный статус
kubectl describe mariadbrestore trade-restore -n mariadb
```

---

## Обновление оператора

### 1. Собрать новую версию

```bash
docker buildx build \
  --platform linux/amd64 \
  -t cr.home.fwz.ru/homelab/operator_mariadb:0.2 \
  --push \
  .
```

### 2. Обновить CRD (если изменились types)

```bash
make manifests
kubectl apply -f config/crd/bases/mariadb.fwz.ru_mariadbrestores.yaml
```

### 3. Обновить Deployment

```bash
kubectl set image deployment/mariadb-restore-operator \
  manager=cr.home.fwz.ru/homelab/operator_mariadb:0.2 \
  -n mariadb-restore-operator-system

# Или пересоздать
kubectl delete deployment mariadb-restore-operator \
  -n mariadb-restore-operator-system
kubectl apply -f config/manager/deployment.yaml
```

### 4. Проверить обновление

```bash
kubectl get pods -n mariadb-restore-operator-system
kubectl logs -f -n mariadb-restore-operator-system \
  -l control-plane=controller-manager
```

---

## Удаление оператора

```bash
# Удалить все restore ресурсы
kubectl delete mariadbrestore --all --all-namespaces

# Удалить deployment
kubectl delete -f deploy/all-in-one.yaml

# Удалить CRD (опционально, удалит все данные!)
kubectl delete crd mariadbrestores.mariadb.fwz.ru

# Удалить namespace
kubectl delete namespace mariadb-restore-operator-system
```

---

## Troubleshooting

### Проблема: Pod не запускается

```bash
# Проверить события
kubectl describe pod -n mariadb-restore-operator-system \
  -l control-plane=controller-manager

# Проверить image pull
kubectl get events -n mariadb-restore-operator-system --sort-by='.lastTimestamp'
```

**Решение:**
- Проверить доступность registry: `docker pull cr.home.fwz.ru/homelab/operator_mariadb:0.1`
- Проверить imagePullSecrets если registry приватный
- Проверить imagePullPolicy (Always/IfNotPresent)

### Проблема: Оператор не видит MariaDBRestore

```bash
# Проверить RBAC
kubectl auth can-i list mariadbrestores.mariadb.fwz.ru \
  --as=system:serviceaccount:mariadb-restore-operator-system:mariadb-restore-operator

# Проверить CRD
kubectl get crd mariadbrestores.mariadb.fwz.ru -o yaml
```

**Решение:**
- Установить CRD: `kubectl apply -f config/crd/bases/mariadb.fwz.ru_mariadbrestores.yaml`
- Проверить ClusterRole и ClusterRoleBinding

### Проблема: Restore не запускается

```bash
# Проверить события в restore
kubectl describe mariadbrestore trade-restore -n mariadb

# Проверить секреты
kubectl get secret s3-credentials -n mariadb
kubectl get secret mariadb-root -n mariadb
```

**Решение:**
- Создать необходимые секреты
- Проверить права оператора на чтение секретов

### Проблема: MySQL client not found

```bash
# Проверить наличие mysql в образе
kubectl exec -it -n mariadb-restore-operator-system \
  deployment/mariadb-restore-operator -- sh -c "mysql --version"
```

**Решение:**
- Пересобрать образ с обновленным Dockerfile (Alpine + mysql-client)

---

## Production Checklist

- [ ] Образ собран и запушен в registry
- [ ] CRD установлены
- [ ] RBAC настроен (ServiceAccount, ClusterRole, ClusterRoleBinding)
- [ ] Deployment создан с правильным image
- [ ] Resource limits установлены
- [ ] Liveness и Readiness probes работают
- [ ] Секреты созданы (S3, MariaDB, Replication)
- [ ] Мониторинг настроен (логи, метрики)
- [ ] Leader election включен для HA
- [ ] SecurityContext настроен (non-root, capabilities dropped)

---

## Next Steps

1. **Helm Chart** - создать для упрощения установки
2. **Metrics** - добавить Prometheus метрики
3. **Webhooks** - добавить валидацию и мутацию
4. **CI/CD** - автоматическая сборка и деплой
5. **Documentation** - полная документация API
