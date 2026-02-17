# Мониторинг прогресса восстановления

MariaDB Restore Operator предоставляет детальную информацию о прогрессе восстановления в реальном времени.

## Обзор

Прогресс отслеживается на двух этапах:

1. **Downloading** - скачивание бэкапа из S3
2. **Restoring** - восстановление базы данных

## Быстрый просмотр прогресса

### kubectl get

Самый простой способ - использовать `kubectl get`:

```bash
kubectl get mdbr -n mariadb

# Вывод:
NAME            PHASE        PROGRESS   DATABASE   REPLICATION   AGE
trade-restore   Restoring    45.2%      trade      true          3m
```

Колонка `PROGRESS` показывает текущий процент завершения.

### kubectl describe

Для более детальной информации:

```bash
kubectl describe mdbr trade-restore -n mariadb
```

<details>
<summary>Пример вывода</summary>

```yaml
Name:         trade-restore
Namespace:    mariadb
API Version:  mariadb.fwz.ru/v1alpha1
Kind:         MariaDBRestore

Status:
  Phase: Restoring
  Message: Restoring: 45.2% complete, 12543 lines processed (287 lines/sec), operation: INSERT, ETA: ~5 min

  Restore Progress:
    Processed Lines:          12543
    Percent Complete:         45.2
    Current Operation:        INSERT
    Lines Per Second:         287
    Estimated Time Remaining: 300  # секунд
    Last Update Time:         2025-10-31T14:23:45Z

  Backup File:     trade.20251031.gz
  Backup Size:     245 MiB
  Restore Start Time: 2025-10-31T14:20:15Z
```
</details>

## Детальный мониторинг

### Используя kubectl с JSON/YAML

Получить полный статус в JSON:

```bash
kubectl get mdbr trade-restore -n mariadb -o json | jq '.status'
```

Или только прогресс:

```bash
kubectl get mdbr trade-restore -n mariadb \
  -o jsonpath='{.status.restoreProgress}' | jq
```

<details>
<summary>Пример вывода</summary>

```json
{
  "processedLines": 12543,
  "percentComplete": 45.2,
  "currentOperation": "INSERT",
  "linesPerSecond": 287,
  "estimatedTimeRemaining": 300,
  "lastUpdateTime": "2025-10-31T14:23:45Z"
}
```
</details>

### Используя custom-columns

Создайте удобный формат вывода:

```bash
kubectl get mdbr -n mariadb -o custom-columns=\
NAME:.metadata.name,\
PHASE:.status.phase,\
PROGRESS:.status.restoreProgress.percentComplete,\
OPERATION:.status.restoreProgress.currentOperation,\
SPEED:.status.restoreProgress.linesPerSecond,\
ETA:.status.restoreProgress.estimatedTimeRemaining
```

Вывод:
```
NAME            PHASE        PROGRESS   OPERATION   SPEED   ETA
trade-restore   Restoring    45.2       INSERT      287     300
```

## Watch режим

Отслеживание прогресса в реальном времени:

```bash
# Обновление каждые 2 секунды
watch -n 2 'kubectl get mdbr trade-restore -n mariadb -o jsonpath="{.status.restoreProgress.percentComplete}%"'

# Или с более подробной информацией
watch -n 2 'kubectl describe mdbr trade-restore -n mariadb | grep -A 10 "Restore Progress"'
```

## Скрипт для мониторинга

Создайте скрипт `monitor-restore.sh`:

```bash
#!/bin/bash

NAMESPACE="${1:-mariadb}"
NAME="${2:-trade-restore}"

echo "Monitoring restore progress for $NAME in $NAMESPACE namespace"
echo "Press Ctrl+C to stop"
echo ""

while true; do
    # Получаем статус
    PHASE=$(kubectl get mdbr $NAME -n $NAMESPACE -o jsonpath='{.status.phase}' 2>/dev/null)

    if [ -z "$PHASE" ]; then
        echo "❌ Resource not found"
        exit 1
    fi

    case $PHASE in
        "Pending")
            echo "⏳ Pending - waiting to start..."
            ;;
        "Downloading")
            # TODO: Добавить прогресс скачивания когда будет реализовано
            echo "⬇️  Downloading backup from S3..."
            ;;
        "Restoring")
            PERCENT=$(kubectl get mdbr $NAME -n $NAMESPACE -o jsonpath='{.status.restoreProgress.percentComplete}')
            OPERATION=$(kubectl get mdbr $NAME -n $NAMESPACE -o jsonpath='{.status.restoreProgress.currentOperation}')
            SPEED=$(kubectl get mdbr $NAME -n $NAMESPACE -o jsonpath='{.status.restoreProgress.linesPerSecond}')
            ETA=$(kubectl get mdbr $NAME -n $NAMESPACE -o jsonpath='{.status.restoreProgress.estimatedTimeRemaining}')
            LINES=$(kubectl get mdbr $NAME -n $NAMESPACE -o jsonpath='{.status.restoreProgress.processedLines}')

            ETA_MIN=$((ETA / 60))

            # Рисуем прогресс-бар
            PERCENT_INT=${PERCENT%.*}
            BARS=$((PERCENT_INT / 2))
            SPACES=$((50 - BARS))

            BAR=$(printf "%${BARS}s" | tr ' ' '█')
            SPACE=$(printf "%${SPACES}s")

            clear
            echo "╔════════════════════════════════════════════════════════════════╗"
            echo "║  MariaDB Restore Progress                                     ║"
            echo "╠════════════════════════════════════════════════════════════════╣"
            printf "║  [%s%s] %5.1f%%                              ║\n" "$BAR" "$SPACE" "$PERCENT"
            echo "╠════════════════════════════════════════════════════════════════╣"
            printf "║  Operation:    %-47s║\n" "$OPERATION"
            printf "║  Lines:        %-47s║\n" "$LINES"
            printf "║  Speed:        %-47s║\n" "${SPEED%.*} lines/sec"
            if [ "$ETA_MIN" -gt 0 ]; then
                printf "║  ETA:          %-47s║\n" "~${ETA_MIN} min"
            else
                printf "║  ETA:          %-47s║\n" "< 1 min"
            fi
            echo "╚════════════════════════════════════════════════════════════════╝"
            ;;
        "ConfiguringReplication")
            echo "🔄 Configuring replication..."
            ;;
        "Ready")
            echo "✅ Restore completed successfully!"
            exit 0
            ;;
        "Failed")
            MESSAGE=$(kubectl get mdbr $NAME -n $NAMESPACE -o jsonpath='{.status.message}')
            echo "❌ Restore failed: $MESSAGE"
            exit 1
            ;;
    esac

    sleep 2
done
```

Использование:

```bash
chmod +x monitor-restore.sh
./monitor-restore.sh mariadb trade-restore
```

## Понимание полей прогресса

### ProcessedLines
Количество обработанных строк SQL из дампа.

```bash
kubectl get mdbr trade-restore -n mariadb \
  -o jsonpath='{.status.restoreProgress.processedLines}'
```

### PercentComplete
Процент завершения (0-100%). Рассчитывается на основе:
- Текущей операции (CREATE TABLE = 10%, INSERT = 30-70%, CREATE INDEX = 85%)
- Количества обработанных строк
- Эмпирических данных о типичных дампах

```bash
kubectl get mdbr trade-restore -n mariadb \
  -o jsonpath='{.status.restoreProgress.percentComplete}%'
```

### CurrentOperation
Текущая SQL операция:
- `CREATE DATABASE` - создание базы данных
- `CREATE TABLE` - создание таблиц (начальная фаза, ~10%)
- `INSERT` - вставка данных (основная фаза, ~30-70%)
- `CREATE INDEX` - создание индексов (финальная фаза, ~85%)
- `ALTER TABLE` - модификация таблиц

```bash
kubectl get mdbr trade-restore -n mariadb \
  -o jsonpath='{.status.restoreProgress.currentOperation}'
```

### LinesPerSecond
Скорость восстановления в строках SQL в секунду.

Типичные значения:
- 100-500 lines/sec - медленно (большие INSERT, сложные индексы)
- 500-2000 lines/sec - нормально
- 2000+ lines/sec - быстро (CREATE TABLE, простые INSERT)

```bash
kubectl get mdbr trade-restore -n mariadb \
  -o jsonpath='{.status.restoreProgress.linesPerSecond}'
```

### EstimatedTimeRemaining
Примерное оставшееся время в секундах.

⚠️ **Важно:** Это оценочное значение, основанное на:
- Прошедшем времени
- Текущей скорости
- Типе операций

Фактическое время может отличаться.

```bash
ETA=$(kubectl get mdbr trade-restore -n mariadb \
  -o jsonpath='{.status.restoreProgress.estimatedTimeRemaining}')
echo "$((ETA / 60)) minutes"
```

## Логи оператора

Для более детальной информации смотрите логи оператора:

```bash
# Получить pod оператора
POD=$(kubectl get pods -n mariadb-operator-system \
  -l control-plane=controller-manager \
  -o jsonpath='{.items[0].metadata.name}')

# Следить за логами
kubectl logs -f $POD -n mariadb-operator-system

# Или с фильтрацией
kubectl logs -f $POD -n mariadb-operator-system | grep "Restoring\|Progress"
```

Пример логов:

```
2025-10-31T14:20:15Z INFO Starting database restore database="trade" dumpPath="/tmp/mariadb-restore/mariadb/trade-restore/trade.20251031.gz"
2025-10-31T14:20:20Z INFO Progress update percentComplete=10.0 operation="CREATE TABLE" lines=234 speed=46.8
2025-10-31T14:21:35Z INFO Progress update percentComplete=30.0 operation="INSERT" lines=5432 speed=312.5
2025-10-31T14:23:45Z INFO Progress update percentComplete=50.0 operation="INSERT" lines=12543 speed=287.0 eta="~5 min"
```

## Prometheus метрики

*(Планируется)*

В будущих версиях будут доступны Prometheus метрики:

```promql
# Процент завершения
mariadb_restore_progress_percent{namespace="mariadb",name="trade-restore"}

# Скорость восстановления
mariadb_restore_lines_per_second{namespace="mariadb",name="trade-restore"}

# ETA
mariadb_restore_eta_seconds{namespace="mariadb",name="trade-restore"}
```

## Events

Kubernetes Events также содержат информацию о прогрессе:

```bash
kubectl get events -n mariadb --field-selector involvedObject.name=trade-restore

# Или в watch режиме
kubectl get events -n mariadb --field-selector involvedObject.name=trade-restore --watch
```

## Частые вопросы

### Почему процент не увеличивается линейно?

Восстановление MariaDB - неравномерный процесс:
- CREATE TABLE выполняется быстро
- INSERT может быть медленным для больших таблиц
- CREATE INDEX может занимать значительное время
- Процент рассчитывается эмпирически на основе типичных паттернов

### Почему ETA меняется?

ETA пересчитывается каждые 5 секунд на основе текущей скорости. Скорость может меняться в зависимости от:
- Типа текущей операции
- Размера таблиц
- Нагрузки на сервер MariaDB
- I/O производительности

### Как часто обновляется прогресс?

Прогресс обновляется в CRD Status каждые **5 секунд** (см. `controllers/mariadbrestore_controller.go:403`).

### Можно ли ускорить восстановление?

Да, несколько способов:
1. Увеличить ресурсы MariaDB pod (CPU, Memory)
2. Использовать быстрое хранилище (SSD)
3. Отключить strict mode (уже сделано в операторе)
4. Для очень больших дампов - восстанавливать на отдельном сервере

## Примеры для разных сценариев

### Маленький дамп (< 100 MB)

```bash
# Обычно восстанавливается за 1-3 минуты
kubectl get mdbr small-db-restore -n mariadb -w
```

### Средний дамп (100 MB - 1 GB)

```bash
# 3-10 минут, используйте скрипт мониторинга
./monitor-restore.sh mariadb medium-db-restore
```

### Большой дамп (> 1 GB)

```bash
# 10-60+ минут, рекомендуется фоновый мониторинг
./monitor-restore.sh mariadb large-db-restore > restore.log 2>&1 &

# Периодически проверяйте
tail -f restore.log
```

## См. также

- [RECONCILIATION_SAFETY.md](RECONCILIATION_SAFETY.md) - Защита от повторного восстановления
- [QUICKSTART.md](QUICKSTART.md) - Быстрый старт
- [README.md](README.md) - Общая документация
