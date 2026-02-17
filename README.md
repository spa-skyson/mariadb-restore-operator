# MariaDB Restore Operator

Kubernetes-оператор для декларативного восстановления баз данных MariaDB из S3-совместимого хранилища с опциональной настройкой master-slave репликации.

## Возможности

- **Декларативный подход** -- восстановление описывается через CRD `MariaDBRestore`
- **Reconciliation loop** -- автоматическое восстановление после сбоев и перезапусков пода
- **Восстановление из S3** -- поддержка AWS S3, MinIO и других S3-совместимых хранилищ
- **Автовыбор бэкапа по дате** -- автоматический выбор файла за текущий день по префиксу
- **GTID-репликация** -- автоматическое извлечение GTID-позиции из дампа
- **Binlog-репликация** -- ручное указание файла и позиции binlog
- **Прогресс восстановления** -- отслеживание процента, скорости, ETA в реальном времени
- **Идемпотентность** -- защита от повторного восстановления при перезапусках оператора
- **Устойчивость к сбоям** -- автоочистка частично восстановленной БД и повтор (до 3 попыток)

## Архитектура

```
                 MariaDBRestore CR
                       |
                       v
              +-----------------+
              |  Reconciler     |
              |  (control loop) |
              +--------+--------+
                       |
            +----------+----------+
            |                     |
       +----v----+          +-----v------+
       | S3 клиент|         | MariaDB    |
       | (pkg/s3) |         | (pkg/mariadb)|
       +----------+         +------------+
```

### Жизненный цикл восстановления

```
Pending --> Downloading --> Restoring --> ConfiguringReplication --> Ready
                                  |                                  ^
                                  +--- (без репликации) -------------+
(любая фаза) --> Failed
```

| Фаза | Описание |
|------|----------|
| `Pending` | Валидация конфигурации, проверка доступности MariaDB |
| `Downloading` | Скачивание бэкапа из S3 |
| `Restoring` | Восстановление БД из дампа, извлечение GTID/binlog метаданных |
| `ConfiguringReplication` | Настройка репликации (если включена) |
| `Ready` | Успешное завершение |
| `Failed` | Ошибка, требуется ручное вмешательство |

## Быстрый старт

### 1. Установка оператора

```bash
# Через Helm
helm install mariadb-restore-operator charts/mariadb-restore-operator \
  -n mariadb-restore-operator-system --create-namespace
```

### 2. Создание секретов

```bash
# S3 credentials
kubectl create secret generic s3-credentials \
  --from-literal=access-key-id=YOUR_ACCESS_KEY \
  --from-literal=secret-access-key=YOUR_SECRET_KEY \
  -n mariadb

# MariaDB root password
kubectl create secret generic mariadb-root \
  --from-literal=password=YOUR_ROOT_PASSWORD \
  -n mariadb

# (Опционально) Пароль для репликации
kubectl create secret generic replication-credentials \
  --from-literal=password=YOUR_REPL_PASSWORD \
  -n mariadb
```

### 3. Создание ресурса MariaDBRestore

```yaml
apiVersion: mariadb.fwz.ru/v1alpha1
kind: MariaDBRestore
metadata:
  name: my-restore
  namespace: mariadb
spec:
  mariadb:
    name: mariadb-replica
    namespace: mariadb
    database: mydb
    rootPasswordSecret:
      name: mariadb-root
      key: password

  s3:
    bucket: backup
    endpoint: s3.example.com
    region: us-east-1
    useTodayBackup: true
    backupPrefix: "mydb."
    credentialsSecret:
      name: s3-credentials
    tls:
      enabled: true
```

```bash
kubectl apply -f my-restore.yaml
```

### 4. Наблюдение за процессом

```bash
# Статус в реальном времени
kubectl get mdbr -n mariadb -w

# NAME         PHASE       PROGRESS   DATABASE   REPLICATION   AGE
# my-restore   Restoring   45.2%      mydb       false         3m

# Детальный статус
kubectl describe mdbr my-restore -n mariadb
```

## Примеры конфигурации

### Простое восстановление (без репликации)

Восстановление конкретного файла из S3:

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
    fileName: "trade.20251002.gz"
    credentialsSecret:
      name: s3-credentials
    tls:
      enabled: true
```

### Восстановление с автовыбором файла по дате

Автоматически выбирается файл `trade.YYYYMMDD.gz` за текущий день:

```yaml
apiVersion: mariadb.fwz.ru/v1alpha1
kind: MariaDBRestore
metadata:
  name: trade-daily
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
    tls:
      enabled: true
      insecureSkipVerify: false
```

### Восстановление + GTID-репликация

GTID-позиция автоматически извлекается из дампа:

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
    useTodayBackup: true
    backupPrefix: "trade."
    credentialsSecret:
      name: s3-credentials
    tls:
      enabled: true
      insecureSkipVerify: false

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

  stagingStorage:
    size: 20Gi
    storageClassName: longhorn-pg
```

**Подготовка мастера:**

```sql
CREATE USER 'replication_user'@'%' IDENTIFIED BY 'password';
GRANT REPLICATION SLAVE ON *.* TO 'replication_user'@'%';
FLUSH PRIVILEGES;
```

### Восстановление + Binlog Position репликация

Для случаев, когда GTID недоступен:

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
    tls:
      enabled: true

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

**Получение binlog-позиции на мастере:**

```sql
SHOW MASTER STATUS;
```

## Справочник полей CRD

### `spec.mariadb`

| Поле | Тип | Обязательное | Описание |
|------|-----|:---:|----------|
| `name` | string | да | Имя MariaDB-сервиса в Kubernetes |
| `namespace` | string | да | Namespace целевого MariaDB |
| `database` | string | да | Имя базы данных для восстановления |
| `rootPasswordSecret.name` | string | да | Имя Secret с root-паролем |
| `rootPasswordSecret.key` | string | да | Ключ в Secret |

### `spec.s3`

| Поле | Тип | По умолчанию | Описание |
|------|-----|:---:|----------|
| `bucket` | string | -- | Имя S3-бакета (обязательное) |
| `endpoint` | string | -- | Endpoint S3 (обязательное) |
| `region` | string | -- | Регион S3 (обязательное) |
| `useTodayBackup` | bool | `true` | Автовыбор файла по текущей дате |
| `backupPrefix` | string | -- | Префикс для автодатированных файлов (например `"trade."`) |
| `fileName` | string | -- | Конкретное имя файла (при `useTodayBackup: false`) |
| `credentialsSecret.name` | string | -- | Имя Secret с S3-ключами (обязательное) |
| `tls.enabled` | bool | `true` | Использовать TLS для S3 |
| `tls.insecureSkipVerify` | bool | `false` | Пропустить проверку сертификата |

### `spec.replication`

| Поле | Тип | По умолчанию | Описание |
|------|-----|:---:|----------|
| `enabled` | bool | -- | Включить настройку репликации |
| `master.host` | string | -- | Хост мастера |
| `master.port` | int32 | `3306` | Порт мастера |
| `master.user` | string | -- | Пользователь для репликации |
| `master.passwordSecret.name` | string | -- | Secret с паролем |
| `master.passwordSecret.key` | string | -- | Ключ в Secret |
| `master.ssl` | bool | `false` | Использовать SSL при подключении к мастеру |
| `master.sslSkipVerify` | bool | `false` | Пропустить проверку SSL-сертификата |
| `useGTID` | bool | `true` | Использовать GTID-репликацию |
| `gtidAutoFallback` | bool | `false` | Автофоллбэк на current_pos |
| `binlogPosition.file` | string | -- | Файл binlog (при `useGTID: false`) |
| `binlogPosition.position` | int64 | -- | Позиция в binlog |

### `spec.stagingStorage`

| Поле | Тип | По умолчанию | Описание |
|------|-----|:---:|----------|
| `size` | string | `15Gi` | Размер PVC для временного хранения дампа |
| `storageClassName` | string | -- | StorageClass для PVC |

## Мониторинг

### Просмотр статуса

```bash
# Список всех восстановлений
kubectl get mdbr -n mariadb

# Наблюдение в реальном времени
kubectl get mdbr -n mariadb -w

# Детальная информация
kubectl describe mdbr trade-restore -n mariadb

# JSON-прогресс
kubectl get mdbr trade-restore -n mariadb \
  -o jsonpath='{.status.restoreProgress}' | jq
```

### Поля прогресса

| Поле | Описание |
|------|----------|
| `processedLines` | Обработано SQL-строк |
| `totalLines` | Всего строк (оценка) |
| `percentComplete` | Процент завершения (0-100) |
| `currentOperation` | Текущая SQL-операция (INSERT, CREATE TABLE, ...) |
| `linesPerSecond` | Скорость обработки |
| `estimatedTimeRemaining` | Оставшееся время (секунды) |

### Статус репликации

```bash
# Проверка состояния репликации
kubectl get mdbr trade-restore -n mariadb \
  -o jsonpath='{.status.replicationStatus}' | jq

# Отставание от мастера
kubectl get mdbr trade-restore -n mariadb \
  -o jsonpath='{.status.replicationStatus.secondsBehindMaster}'
```

### Логи оператора

```bash
kubectl logs -f deployment/mariadb-restore-operator-controller-manager \
  -n mariadb-restore-operator-system
```

## Helm chart

### Установка

```bash
helm install mariadb-restore-operator charts/mariadb-restore-operator \
  -n mariadb-restore-operator-system --create-namespace
```

### Основные параметры (`values.yaml`)

| Параметр | По умолчанию | Описание |
|----------|:---:|----------|
| `replicaCount` | `1` | Количество реплик оператора |
| `image.repository` | `cr.home.fwz.ru/homelab/operator_mariadb` | Образ оператора |
| `image.tag` | `0.3.2` | Версия образа |
| `image.pullPolicy` | `Always` | Политика загрузки образа |
| `leaderElection.enabled` | `true` | Leader election для HA |
| `resources.limits.cpu` | `500m` | CPU лимит |
| `resources.limits.memory` | `512Mi` | Memory лимит |
| `resources.requests.cpu` | `100m` | CPU запрос |
| `resources.requests.memory` | `128Mi` | Memory запрос |
| `securityContext.runAsNonRoot` | `true` | Запуск без root |
| `nodeSelector` | `{}` | Привязка к узлам |
| `tolerations` | `[]` | Tolerations для пода |
| `affinity` | `{}` | Affinity-правила |
| `extraEnv` | `[]` | Дополнительные переменные окружения |

### Пример с переопределениями

```bash
helm install mariadb-restore-operator charts/mariadb-restore-operator \
  -n mariadb-restore-operator-system --create-namespace \
  --set image.tag=0.3.2 \
  --set resources.limits.memory=1Gi \
  --set leaderElection.enabled=true
```

## Сборка из исходников

```bash
cd operator

# Установка CRD
make install

# Локальный запуск (подключается к текущему kubeconfig)
make run

# Сборка Docker-образа
make docker-build IMG=my-registry/mariadb-restore-operator:latest

# Push образа
make docker-push IMG=my-registry/mariadb-restore-operator:latest
```

## Troubleshooting

### Восстановление зависло в Downloading

```bash
# Проверьте S3-доступ
kubectl get secret s3-credentials -n mariadb -o yaml

# Проверьте логи оператора
kubectl logs -f deployment/mariadb-restore-operator-controller-manager \
  -n mariadb-restore-operator-system
```

### Восстановление завершилось с ошибкой

```bash
# Сообщение об ошибке
kubectl get mdbr trade-restore -n mariadb -o jsonpath='{.status.message}'

# Количество попыток
kubectl get mdbr trade-restore -n mariadb -o jsonpath='{.status.restoreAttempts}'
```

### Репликация не запускается

```bash
# Проверьте статус в MariaDB
kubectl exec -it mariadb-replica-0 -n mariadb -- mariadb -u root -p -e "SHOW SLAVE STATUS\G"

# Ключевые поля:
# Slave_IO_Running: Yes
# Slave_SQL_Running: Yes
# Seconds_Behind_Master: 0
# Last_IO_Error: (пусто)
# Last_SQL_Error: (пусто)
```

### TLS-ошибки при подключении к S3

Для самоподписанных сертификатов:

```yaml
s3:
  tls:
    enabled: true
    insecureSkipVerify: true
```

### Повторное восстановление

Оператор защищен от повторного восстановления. Для принудительного повтора удалите и пересоздайте ресурс:

```bash
kubectl delete mdbr trade-restore -n mariadb
kubectl apply -f trade-restore.yaml
```

## Структура проекта

```
mariadb-restore-operator/
├── charts/mariadb-restore-operator/   # Helm chart
│   ├── Chart.yaml
│   ├── values.yaml
│   ├── crds/                          # CRD-манифест
│   └── templates/                     # Kubernetes-шаблоны
│
└── operator/                          # Исходный код оператора
    ├── cmd/main.go                    # Точка входа
    ├── api/v1alpha1/                  # CRD-типы
    │   └── mariadbrestore_types.go
    ├── controllers/                   # Логика reconciliation
    │   ├── mariadbrestore_controller.go
    │   ├── backup_downloader.go       # Загрузка из S3
    │   ├── database_restorer.go       # Восстановление БД
    │   ├── replication_configurator.go # Настройка репликации
    │   └── status_updater.go          # Обновление статусов
    ├── pkg/
    │   ├── s3/                        # S3-клиент (AWS SDK v2)
    │   └── mariadb/                   # MariaDB-клиент
    ├── config/
    │   ├── crd/bases/                 # Сгенерированный CRD
    │   ├── rbac/                      # RBAC-роли
    │   └── samples/                   # Примеры конфигурации
    ├── Dockerfile
    ├── Makefile
    └── go.mod
```

## Лицензия

BSD-3-Clause
