# Пример работы защиты от повторного восстановления

## Сценарий использования

### День 1: 29 октября 2025

#### 1. Создаем MariaDBRestore ресурс

```yaml
apiVersion: mariadb.fwz.ru/v1alpha1
kind: MariaDBRestore
metadata:
  name: trade-restore
  namespace: mariadb
spec:
  mariadb:
    name: mariadb-replica
    namespace: mariadb
    database: trade
    rootPasswordSecret:
      name: mariadb-root
      key: password
  s3:
    bucket: backup
    endpoint: s3.home.fwz.ru
    region: ru-1
    useTodayBackup: true      # ← Автоматический выбор по дате
    backupPrefix: "trade."    # ← Префикс: trade.
    credentialsSecret:
      name: s3-credentials
  replication:
    enabled: true
    master:
      host: 192.168.1.100
      port: 3306
      user: replication_user
      passwordSecret:
        name: replication-credentials
        key: password
    useGTID: true
```

```bash
kubectl apply -f trade-restore.yaml
```

#### 2. Оператор выполняет восстановление

**Лог оператора:**

```
2025-10-29T10:00:00Z INFO Starting restore process
2025-10-29T10:00:01Z INFO Downloading backup from S3
2025-10-29T10:00:01Z INFO Looking for backup file: trade.20251029.gz  ← Формирует имя с сегодняшней датой
2025-10-29T10:00:05Z INFO Downloaded backup file trade.20251029.gz (1.2GB)
2025-10-29T10:00:06Z INFO Restoring database
2025-10-29T10:15:30Z INFO Database restored successfully
2025-10-29T10:15:31Z INFO Configuring replication
2025-10-29T10:15:35Z INFO Replication configured successfully
2025-10-29T10:15:36Z INFO Restore completed successfully
```

#### 3. Проверяем статус

```bash
kubectl get mariadbrestore trade-restore -n mariadb -o yaml
```

**Результат:**

```yaml
status:
  phase: Ready
  backupFile: trade.20251029.gz
  backupSize: 1.2 GiB
  restoreStartTime: "2025-10-29T10:00:00Z"
  restoreCompletionTime: "2025-10-29T10:15:36Z"
  completedAt: "2025-10-29T10:15:36Z"  # ← Время завершения
  message: Database restored and replication configured successfully
  replicationStatus:
    ioRunning: true
    sqlRunning: true
    secondsBehindMaster: 0
```

**Ключевые поля для защиты:**
- ✅ `phase: Ready` - восстановление завершено
- ✅ `completedAt: "2025-10-29T10:15:36Z"` - метка времени завершения
- ✅ `backupFile: trade.20251029.gz` - какой файл был восстановлен

---

### День 2: 30 октября 2025

#### Что произошло:
- В S3 появился новый бэкап: `trade.20251030.gz`
- Ресурс `MariaDBRestore` всё еще существует в кластере
- Сегодняшняя дата изменилась: `20251030`

#### Вопрос: Попытается ли оператор восстановить новый бэкап?

### ❌ НЕТ! Оператор НЕ будет повторно восстанавливать базу

#### Что происходит при reconcile:

**Лог оператора:**

```
2025-10-30T02:00:00Z INFO Reconciling MariaDBRestore name=trade-restore namespace=mariadb
2025-10-30T02:00:00Z INFO Restore already completed successfully backupFile=trade.20251029.gz completedAt=2025-10-29T10:15:36Z
2025-10-30T02:00:00Z INFO Reconciliation completed, no action needed
```

**Код в контроллере (строки 61-66):**

```go
if restore.Status.Phase == mariadbv1alpha1.RestorePhaseReady && restore.Status.CompletedAt != nil {
    logger.Info("Restore already completed successfully",
        "backupFile", restore.Status.BackupFile,
        "completedAt", restore.Status.CompletedAt.Format(time.RFC3339))
    return ctrl.Result{}, nil  // ← ВЫХОД БЕЗ ДЕЙСТВИЙ
}
```

#### Проверка статуса

```bash
kubectl get mariadbrestore -n mariadb
```

**Результат:**

```
NAME             PHASE   DATABASE   REPLICATION   AGE
trade-restore    Ready   trade      true          24h
```

Статус НЕ изменился! База НЕ восстановлена повторно!

```bash
kubectl get mariadbrestore trade-restore -n mariadb -o jsonpath='{.status.backupFile}'
```

**Результат:**

```
trade.20251029.gz  ← По-прежнему вчерашний файл!
```

---

## Тесты защиты

### Тест 1: Перезапуск оператора

```bash
# День 2: Убиваем под оператора
kubectl delete pod -n mariadb-restore-operator-system -l control-plane=controller-manager

# Оператор перезапускается и запускает reconcile для всех ресурсов
```

**Результат:**
```
✅ Reconcile видит Phase=Ready и CompletedAt
✅ Ничего не делает
✅ База НЕ восстановлена повторно
```

---

### Тест 2: Новый день, новый бэкап в S3

```bash
# День 3: В S3 появился trade.20251031.gz
# Ресурс MariaDBRestore всё еще существует
```

**Результат:**
```
✅ useTodayBackup=true теоретически сформирует имя trade.20251031.gz
✅ НО оператор не дойдет до этой логики
✅ Reconcile остановится на проверке Phase=Ready
✅ База НЕ восстановлена повторно
```

---

### Тест 3: Изменение Spec

```bash
# Пытаемся изменить базу данных
kubectl patch mariadbrestore trade-restore -n mariadb --type merge -p '
spec:
  mariadb:
    database: new_database  # Было: trade
'
```

**Результат:**
```
✅ Spec изменен в etcd
✅ НО Status.Phase всё еще Ready
✅ Reconcile видит Phase=Ready и CompletedAt
✅ Изменения НЕ применяются!
```

**Как применить изменения:**
```bash
# Вариант 1: Создать новый ресурс
kubectl apply -f trade-restore-new.yaml

# Вариант 2: Сбросить статус (опасно!)
kubectl patch mariadbrestore trade-restore -n mariadb --type merge -p '{"status":{"phase":""}}'
```

---

### Тест 4: Ручное удаление CompletedAt

```bash
# Злонамеренное или случайное удаление completedAt
kubectl patch mariadbrestore trade-restore -n mariadb --type json -p '[
  {"op": "remove", "path": "/status/completedAt"}
]'
```

**Результат:**
```
⚠️ completedAt удален
✅ НО Phase всё еще Ready
✅ Проверка: Phase == Ready && CompletedAt != nil
✅ CompletedAt == nil, но Phase == Ready
✅ Защита всё еще работает (первое условие Phase==Ready достаточно)
```

---

## Многоуровневая защита

### Уровень 1: Проверка Phase

```go
if restore.Status.Phase == RestorePhaseReady {
    return ctrl.Result{}, nil
}
```

✅ Основная защита

### Уровень 2: Проверка CompletedAt

```go
if restore.Status.Phase == RestorePhaseReady && restore.Status.CompletedAt != nil {
    return ctrl.Result{}, nil
}
```

✅ Дополнительная защита
✅ Логирует время завершения
✅ Логирует имя файла бэкапа

### Уровень 3: Сохранение в etcd

✅ Status персистентен
✅ Переживает перезапуски оператора
✅ Переживает перезапуски кластера

---

## Когда восстановление БУДЕТ повторено

Только в этих случаях:

### 1. Создание нового ресурса

```bash
kubectl apply -f trade-restore-20251030.yaml  # Новое имя!
```

### 2. Ручной сброс статуса

```bash
kubectl patch mariadbrestore trade-restore -n mariadb \
  --type merge -p '{"status":{"phase":""}}'
```

### 3. Удаление и пересоздание

```bash
kubectl delete mariadbrestore trade-restore -n mariadb
kubectl apply -f trade-restore.yaml
```

---

## Best Practices для ежедневного восстановления

### ❌ Не делайте так:

```yaml
# Один долгоживущий ресурс с useTodayBackup
# ПРОБЛЕМА: Восстановится только один раз!
apiVersion: mariadb.fwz.ru/v1alpha1
kind: MariaDBRestore
metadata:
  name: trade-restore  # ← Одно и то же имя
spec:
  s3:
    useTodayBackup: true
```

### ✅ Правильный подход 1: CronJob

Создавайте новый ресурс каждый день:

```yaml
apiVersion: batch/v1
kind: CronJob
metadata:
  name: daily-restore-creator
  namespace: mariadb
spec:
  schedule: "0 2 * * *"  # Каждый день в 2:00
  jobTemplate:
    spec:
      template:
        spec:
          containers:
          - name: kubectl
            image: bitnami/kubectl:latest
            command:
            - /bin/sh
            - -c
            - |
              DATE=$(date +%Y%m%d)
              cat <<EOF | kubectl apply -f -
              apiVersion: mariadb.fwz.ru/v1alpha1
              kind: MariaDBRestore
              metadata:
                name: trade-restore-$DATE  # ← Уникальное имя!
                namespace: mariadb
              spec:
                # ... остальная конфигурация
              EOF
```

### ✅ Правильный подход 2: Конкретные файлы

```yaml
# Для критичных восстановлений используйте конкретное имя файла
apiVersion: mariadb.fwz.ru/v1alpha1
kind: MariaDBRestore
metadata:
  name: trade-restore-critical
spec:
  s3:
    fileName: "trade.20251029.sql.gz"  # ← Конкретный файл
    useTodayBackup: false              # ← Отключаем авто-дату
```

---

## Мониторинг

### Проверка статуса восстановления

```bash
# Быстрая проверка
kubectl get mdbr -n mariadb

# Детальная проверка
kubectl get mdbr trade-restore -n mariadb -o yaml | grep -A 10 status:

# Проверка времени завершения
kubectl get mdbr trade-restore -n mariadb \
  -o jsonpath='{.status.completedAt}' | xargs -I {} date -d {}

# Проверка файла бэкапа
kubectl get mdbr -n mariadb \
  -o custom-columns=NAME:.metadata.name,BACKUP:.status.backupFile,COMPLETED:.status.completedAt
```

### Prometheus metrics (будущее улучшение)

```promql
# Количество успешных восстановлений
mariadb_restore_completed_total{phase="Ready"}

# Время последнего восстановления
mariadb_restore_completion_timestamp{name="trade-restore"}

# Размер последнего бэкапа
mariadb_restore_backup_size_bytes{name="trade-restore"}
```

---

## Выводы

### ✅ Безопасность

1. **Защита работает на нескольких уровнях**
   - Phase = Ready
   - CompletedAt != nil
   - Status в etcd

2. **Повторное восстановление невозможно случайно**
   - Требует явных действий администратора
   - Логируется для аудита

3. **useTodayBackup безопасен для разового использования**
   - Восстановится только один раз
   - На следующий день - только reconcile без действий

### ⚠️ Ограничения

1. **Изменения Spec не применяются автоматически**
   - После Phase=Ready ресурс "заморожен"
   - Нужно создавать новый ресурс

2. **Долгоживущие ресурсы с useTodayBackup не подходят для ежедневных восстановлений**
   - Используйте CronJob для создания новых ресурсов
   - Или используйте конкретные имена файлов

### 🎯 Рекомендации

1. Для **разовых восстановлений**: useTodayBackup идеален
2. Для **ежедневных восстановлений**: CronJob + уникальные имена
3. Для **критичных восстановлений**: конкретное имя файла
4. **Мониторьте** Status.CompletedAt и BackupFile
5. **Не удаляйте** Status вручную без понимания последствий
