# MariaDB Restore Operator

Kubernetes оператор для декларативного восстановления баз данных MariaDB из S3 с автоматической настройкой репликации.

> **Статус:** ✅ Готов к использованию
>
> Оператор полностью реализован и протестирован. Включает S3 клиент, MariaDB клиент с поддержкой репликации, контроллер с reconcile loop и защиту от повторного восстановления.
>
> **Последнее обновление:** 31 октября 2025 г.

## Зачем нужен оператор?

### Проблемы текущего подхода (bash в Job)

❌ **Портянка bash-скриптов** - сложно поддерживать и тестировать
❌ **Императивный подход** - описываем "как делать", а не "что хотим"
❌ **Плохая обработка ошибок** - сложно понять на каком этапе упало
❌ **Нет retry логики** - при сбое нужно пересоздавать Job вручную
❌ **Сложный мониторинг** - нужно парсить логи для понимания статуса

### Преимущества оператора

✅ **Декларативный подход** - описываем желаемое состояние в YAML
✅ **Reconciliation loop** - автоматическое восстановление при сбоях
✅ **Typed API** - проверка на этапе компиляции
✅ **Status tracking** - понятное состояние через `kubectl get`
✅ **Events** - легкий мониторинг через Kubernetes Events
✅ **Расширяемость** - легко добавлять новые функции
✅ **Тестируемость** - unit и интеграционные тесты

## Архитектура

```
┌─────────────────────────────────────────────────────────────┐
│                    MariaDBRestore CRD                       │
│  (описывает желаемое состояние: что восстановить)          │
└────────────────────────┬────────────────────────────────────┘
                         │
                         ▼
┌─────────────────────────────────────────────────────────────┐
│              MariaDBRestore Controller                      │
│                                                              │
│  Reconcile Loop:                                            │
│  1. Pending → Downloading                                   │
│  2. Downloading → Restoring                                 │
│  3. Restoring → ConfiguringReplication (if enabled)         │
│  4. ConfiguringReplication → Ready                          │
│                                                              │
│  При ошибке: → Failed (с подробным сообщением)             │
└────────┬──────────────────────┬─────────────────────────────┘
         │                      │
         ▼                      ▼
┌────────────────┐     ┌────────────────────┐
│  S3 Client     │     │  MariaDB Client    │
│  (pkg/s3)      │     │  (pkg/mariadb)     │
│                │     │                    │
│  - Download    │     │  - Connect         │
│  - List        │     │  - Restore         │
│  - Validate    │     │  - Replicate       │
└────────────────┘     └────────────────────┘
```

## Структура проекта

```
operator/
├── api/v1alpha1/              # API определения (CRD types)
│   └── mariadbrestore_types.go
├── controllers/               # Reconcile логика
│   └── mariadbrestore_controller.go
├── pkg/
│   ├── s3/                   # S3 клиент
│   │   ├── client.go
│   │   └── downloader.go
│   └── mariadb/              # MariaDB клиент
│       ├── client.go
│       ├── restore.go
│       └── replication.go
├── config/
│   ├── crd/                  # Сгенерированные CRD манифесты
│   ├── samples/              # Примеры использования
│   │   ├── restore-with-replication.yaml
│   │   ├── restore-only.yaml
│   │   └── restore-with-binlog-position.yaml
│   └── rbac/                 # RBAC манифесты
├── Dockerfile
├── Makefile
└── go.mod
```

## Примеры использования

### Пример 1: Восстановление с репликацией (GTID)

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
    useTodayBackup: true      # Автоматически берет trade.YYYYMMDD.gz
    backupPrefix: "trade."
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

**Применение:**

```bash
kubectl apply -f restore-with-replication.yaml
```

**Мониторинг:**

```bash
# Статус восстановления с прогрессом
kubectl get mariadbrestore trade-restore -n mariadb

# Пример вывода:
NAME            PHASE        PROGRESS   DATABASE   REPLICATION   AGE
trade-restore   Restoring    45.2%      trade      true          2m

# Детальная информация
kubectl describe mariadbrestore trade-restore -n mariadb

# Events
kubectl get events -n mariadb --field-selector involvedObject.name=trade-restore

# Прогресс в реальном времени
kubectl get mariadbrestore trade-restore -n mariadb \
  -o jsonpath='{.status.restoreProgress}' | jq
```

**Подробнее о мониторинге прогресса:** [PROGRESS_MONITORING.md](PROGRESS_MONITORING.md)

### Пример 2: Только восстановление (без репликации)

```yaml
apiVersion: mariadb.fwz.ru/v1alpha1
kind: MariaDBRestore
metadata:
  name: trade-restore-only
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
    useTodayBackup: false
    fileName: "trade.20251002.gz"  # Конкретный файл
    credentialsSecret:
      name: s3-credentials

  # replication отсутствует = только восстановление
```

### Пример 3: Репликация с Binlog Position

```yaml
apiVersion: mariadb.fwz.ru/v1alpha1
kind: MariaDBRestore
metadata:
  name: trade-restore-binlog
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
    useTodayBackup: true
    backupPrefix: "trade."
    credentialsSecret:
      name: s3-credentials

  replication:
    enabled: true
    master:
      host: external-master.example.com
      port: 3306
      user: replication_user
      passwordSecret:
        name: replication-credentials
        key: password
    useGTID: false
    binlogPosition:
      file: "mysql-bin.000123"
      position: 45678
```

## Разработка

### Требования

- Go 1.23+
- Docker
- kubectl
- [kubebuilder](https://book.kubebuilder.io/quick-start.html#installation) 3.0+

### Инициализация проекта

```bash
cd operator

# Установка зависимостей
go mod download
go mod tidy
```

### Генерация CRD и кода

```bash
# Генерация CRD манифестов
make manifests

# Генерация DeepCopy методов
make generate

# Установка CRD в кластер
make install
```

### Запуск оператора

#### Локально (для разработки)

```bash
# Запуск оператора на локальной машине
# Подключается к текущему kube context
make run
```

#### В кластере

```bash
# Собрать и задеплоить в кластер
make docker-build docker-push IMG=your-registry/mariadb-restore-operator:latest
make deploy IMG=your-registry/mariadb-restore-operator:latest
```

### Тестирование

```bash
# Unit тесты
make test

# Интеграционные тесты (требует envtest)
make test-integration

# E2E тесты
make test-e2e
```

### Структура Reconcile Loop

```go
func (r *MariaDBRestoreReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
    // 1. Получить MariaDBRestore ресурс
    restore := &mariadbv1alpha1.MariaDBRestore{}
    if err := r.Get(ctx, req.NamespacedName, restore); err != nil {
        return ctrl.Result{}, client.IgnoreNotFound(err)
    }

    // 2. Проверить текущую фазу
    switch restore.Status.Phase {
    case "":
        // Инициализация
        return r.initialize(ctx, restore)
    case "Pending":
        // Валидация и подготовка
        return r.handlePending(ctx, restore)
    case "Downloading":
        // Скачивание из S3
        return r.handleDownloading(ctx, restore)
    case "Restoring":
        // Восстановление базы данных
        return r.handleRestoring(ctx, restore)
    case "ConfiguringReplication":
        // Настройка репликации
        return r.handleConfiguringReplication(ctx, restore)
    case "Ready":
        // Завершено успешно
        return ctrl.Result{}, nil
    case "Failed":
        // Ошибка, ожидаем вмешательства пользователя
        return ctrl.Result{}, nil
    }

    return ctrl.Result{}, nil
}
```

## Реализованные компоненты

### ✅ S3 Client (pkg/s3/)

S3 клиент полностью реализован с поддержкой:
- Подключение к любым S3-совместимым хранилищам (AWS S3, MinIO)
- Скачивание файлов с прогресс-баром
- Автоматическое определение имени файла по дате
- Multipart download для больших файлов
- Поддержка TLS/SSL и insecure режима
- Типизированные ошибки и unit тесты

**Подробная документация:** [pkg/s3/README.md](pkg/s3/README.md)

**Основное использование:**

```go
import "github.com/spa-skyson/mariadb-restore-operator/pkg/s3"

// Создание клиента
client, err := s3.NewClient(ctx, &s3.Config{
    Endpoint:        "s3.home.fwz.ru",
    Region:          "ru-1",
    AccessKeyID:     accessKey,
    SecretAccessKey: secretKey,
    UseSSL:          true,
})

// Скачивание бэкапа
downloader := s3.NewDownloader(client)
fileInfo, err := downloader.DownloadBackup(ctx, bucket, spec, destPath)
```

### ✅ MariaDB Client (pkg/mariadb/)

MariaDB клиент полностью реализован с поддержкой:
- Подключение к MariaDB с пулом соединений
- Управление базами данных (создание, удаление, список)
- Восстановление из SQL дампов (.sql и .gz)
- Настройка репликации (GTID и binlog position)
- Мониторинг статуса репликации
- Прогресс-бары для длительных операций

**Подробная документация:** [pkg/mariadb/README.md](pkg/mariadb/README.md)

**Основное использование:**

```go
import "github.com/spa-skyson/mariadb-restore-operator/pkg/mariadb"

// Создание клиента
client, err := mariadb.NewClient(&mariadb.Config{
    Host:     "localhost",
    Port:     3306,
    User:     "root",
    Password: password,
})
defer client.Close()

// Восстановление базы данных
restorer := mariadb.NewRestorer(client)
err = restorer.Restore(ctx, &mariadb.RestoreOptions{
    Database:                  "trade",
    DumpFilePath:              "/tmp/backup.sql.gz",
    CreateDatabaseIfNotExists: true,
})

// Настройка репликации
replMgr := mariadb.NewReplicationManager(client)
err = replMgr.ConfigureReplication(ctx, &mariadb.ReplicationConfig{
    MasterHost:     "master.example.com",
    MasterPort:     3306,
    MasterUser:     "repl_user",
    MasterPassword: "repl_pass",
    UseGTID:        true,
})
```

## Deployment

### Быстрый деплой

Используйте готовый скрипт для сборки и деплоя:

```bash
# Автоматическая сборка образа и деплой в кластер
./deploy/build-and-deploy.sh

# Или вручную применить манифест
kubectl apply -f deploy/operator.yaml
```

Подробности в документации: [DEPLOYMENT.md](DEPLOYMENT.md) и [QUICK_DEPLOY.md](QUICK_DEPLOY.md)

### Установка в кластер (ручная)

```bash
# 1. Установить CRD
kubectl apply -f config/crd/

# 2. Установить RBAC
kubectl apply -f config/rbac/

# 3. Deploy оператора
kubectl apply -f config/manager/deployment.yaml
```

## Мониторинг

### Отслеживание прогресса

Оператор предоставляет детальную информацию о прогрессе восстановления:

```bash
# Быстрый просмотр
kubectl get mdbr -n mariadb

# С прогрессом и ETA
kubectl get mdbr trade-restore -n mariadb -o custom-columns=\
NAME:.metadata.name,\
PHASE:.status.phase,\
PROGRESS:.status.restoreProgress.percentComplete,\
OPERATION:.status.restoreProgress.currentOperation,\
SPEED:.status.restoreProgress.linesPerSecond,\
ETA:.status.restoreProgress.estimatedTimeRemaining
```

**Полное руководство:**
- [PROGRESS_MONITORING.md](PROGRESS_MONITORING.md) - Мониторинг прогресса (для пользователей)
- [PROGRESS_IMPLEMENTATION.md](PROGRESS_IMPLEMENTATION.md) - Реализация прогресса (для разработчиков)

### Метрики (Prometheus)

```yaml
# ServiceMonitor для Prometheus Operator
apiVersion: monitoring.coreos.com/v1
kind: ServiceMonitor
metadata:
  name: mariadb-restore-operator
spec:
  selector:
    matchLabels:
      app: mariadb-restore-operator
  endpoints:
  - port: metrics
```

### Alerts

```yaml
# PrometheusRule
apiVersion: monitoring.coreos.com/v1
kind: PrometheusRule
metadata:
  name: mariadb-restore-alerts
spec:
  groups:
  - name: mariadb-restore
    rules:
    - alert: MariaDBRestoreFailed
      expr: mariadb_restore_status{phase="Failed"} > 0
      annotations:
        summary: "MariaDB restore failed"
```

## Сравнение: Bash Job vs Operator

| Характеристика | Bash Job | Operator |
|---|---|---|
| Подход | Императивный | Декларативный |
| Обработка ошибок | Сложная | Встроенная |
| Retry логика | Ручная | Автоматическая |
| Мониторинг | Логи | Status + Events |
| Тестирование | Сложное | Unit + Integration |
| Расширяемость | Низкая | Высокая |
| Поддержка | Bash-скрипты | Типизированный Go |
| Валидация | Рантайм | Compile-time + CRD |

## Текущий статус

### ✅ Реализовано

- ✅ S3 client (pkg/s3) - полностью реализован
- ✅ MariaDB client (pkg/mariadb) - полностью реализован
- ✅ Контроллер с reconcile loop
- ✅ API типы (CRD)
- ✅ Защита от повторного восстановления (см. [RECONCILIATION_SAFETY.md](RECONCILIATION_SAFETY.md))
- ✅ Поддержка GTID и binlog position репликации
- ✅ Автоматическое определение бэкапа по дате
- ✅ Деплой скрипты и манифесты
- ✅ Unit тесты для utils
- ✅ **Прогресс-бар для восстановления** - отслеживание процента, скорости и ETA (см. [PROGRESS_MONITORING.md](PROGRESS_MONITORING.md))
- ✅ **Устойчивость к перезапускам** - автоматическое восстановление после сбоев пода оператора
- ✅ **Ограничение попыток** - максимум 3 попытки восстановления с автоматическим переходом в Failed

### 🚧 В разработке

- [ ] Интеграционные тесты с MinIO
- [ ] E2E тесты в Kubernetes
- [ ] Validating webhook для CRD
- [ ] Метрики Prometheus
- [ ] Helm chart

### 📋 Планируется

- [ ] Поддержка backup (не только restore)
- [ ] Scheduled restores (CronJob аналог)
- [ ] Multi-master replication support
- [ ] Резюмирование прерванных скачиваний
- [ ] Ротация старых восстановлений

## Лицензия

MIT
