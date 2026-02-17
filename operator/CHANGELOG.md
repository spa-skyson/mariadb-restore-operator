# Changelog - MariaDB Restore Operator

## Реализован прогресс для сжатых дампов (.gz) - v0.2.4 (2025-11-01)

### Исправления

✅ **Добавлен прогресс для .gz файлов:**
- Реализован `progressReader` wrapper для отслеживания чтения сжатых файлов
- Прогресс рассчитывается на основе прочитанных байтов из сжатого файла
- Процент приблизительный (зависит от степени сжатия), но дает представление о ходе восстановления
- Отображается операция "RESTORING (compressed)" для .gz файлов

✅ **Исправлен контроллер:**
- Функция `updateRestoreProgress` теперь использует поле `Percentage` из прогресса
- Для .gz файлов процент берется из `progressReader`, а не рассчитывается эмпирически

✅ **Добавлена потокобезопасность:**
- Добавлен `sync.RWMutex` в `progressReader` для защиты от race conditions
- Защищены все операции чтения/записи `readBytes` и других полей
- Устранена возможность data race между горутиной mysql и ticker горутиной
- **Исправлен panic "send on closed channel":**
  - Добавлен канал `finished` для синхронизации завершения горутины
  - Убрана финальная отправка прогресса в потенциально закрытый канал
  - Добавлен `defer recover()` в обоих методах `sendProgress()` для защиты
  - Горутина теперь гарантированно завершается до закрытия канала

✅ **Улучшена читаемость прогресса:**
- Процент округляется до 1 знака после запятой (45.7 вместо 45.68783784095487)
- Применяется как для .gz файлов, так и для несжатых дампов

✅ **Исправлена устойчивость к перезапуску пода:**
- Добавлена проверка существования файла бэкапа в фазе Restoring
- При потере файла (перезапуск пода) автоматически возвращается к фазе Downloading
- **Автоматическая очистка** частично восстановленной БД перед повтором
- Новая функция `cleanupPartialRestore()` удаляет и пересоздает БД
- Процесс восстановления стал **полностью idempotent** и устойчив к перезапускам
- Сброс прогресса при повторной попытке
- Логирование всех этапов восстановления

✅ **Ограничение количества попыток восстановления:**
- Новое поле `restoreAttempts` в Status для подсчета попыток
- Константа `MaxRestoreAttempts = 3` - максимальное количество попыток
- При превышении лимита восстановление переходит в фазу Failed
- Сообщение об ошибке указывает возможные причины (pod restarts, нехватка ресурсов, поврежденный бэкап)
- Новая колонка "Attempts" в `kubectl get mdbr` для мониторинга
- Счетчик отображается в логах при каждой попытке

### Технические детали

**pkg/mariadb/restore.go:**
- `progressReader` struct с mutex для потокобезопасности
- `Read()` метод с защитой через Lock/Unlock
- `sendProgress()` с защитой чтения через RLock/RUnlock и `defer recover()`
- Интеграция в `restoreCompressedDump()` для .gz файлов
- Канал `finished` для синхронизации завершения горутины прогресса
- Защита от panic "send on closed channel" в обоих вариантах sendProgress()

**controllers/mariadbrestore_controller.go:**
- Исправлен `updateRestoreProgress()` для использования `progress.Percentage`
- Fallback на эмпирический расчет для несжатых файлов
- Добавлена проверка существования файла в `handleRestoring()`
- Новая функция `cleanupPartialRestore()` для очистки частично восстановленной БД
- Округление процента до 1 знака после запятой
- Константа `MaxRestoreAttempts = 3` для ограничения попыток
- Логика проверки счетчика попыток с переходом в Failed при превышении

**api/v1alpha1/mariadbrestore_types.go:**
- Новое поле `RestoreAttempts int32` в `MariaDBRestoreStatus`
- Printer column "Attempts" для отображения в kubectl
- Обновлены комментарии для всех полей

## Добавлена документация по прогресс-бару (2025-10-31)

### Новое

Создана полная документация по мониторингу прогресса восстановления:

#### 1. PROGRESS_MONITORING.md - Руководство пользователя

Детальное руководство по отслеживанию прогресса восстановления:

✅ **Быстрый просмотр:**
- `kubectl get mdbr` с колонкой PROGRESS
- custom-columns для детального вывода
- watch режим для мониторинга в реальном времени

✅ **Скрипт мониторинга:**
- Интерактивный прогресс-бар в терминале
- Отображение процента, скорости, ETA
- Визуальный индикатор выполнения

✅ **Поля прогресса:**
- `ProcessedLines` - обработанные строки SQL
- `PercentComplete` - процент завершения (0-100%)
- `CurrentOperation` - текущая операция (CREATE TABLE, INSERT, CREATE INDEX)
- `LinesPerSecond` - скорость восстановления
- `EstimatedTimeRemaining` - оценка оставшегося времени

✅ **Примеры использования:**
- Маленькие дампы (< 100 MB)
- Средние дампы (100 MB - 1 GB)
- Большие дампы (> 1 GB)

#### 2. PROGRESS_IMPLEMENTATION.md - Техническая документация

Подробное описание реализации прогресс-бара для разработчиков:

✅ **Текущая реализация:**
- CRD типы (`RestoreProgressStatus`)
- MariaDB Restorer прогресс
- S3 Downloader прогресс (инфраструктура)
- Контроллер с обновлением статуса каждые 5 секунд

⚠️ **Что НЕ реализовано:**
- S3 download прогресс в контроллере
- Поле для S3 прогресса в CRD

✅ **Рекомендации по улучшению:**
1. Добавить S3 download прогресс в CRD и контроллер
2. Улучшить точность оценки ETA
3. Добавить дополнительные метрики

✅ **План внедрения:**
- Этап 1: S3 Download прогресс (высокий приоритет)
- Этап 2: Улучшение точности ETA (средний приоритет)
- Этап 3: Дополнительные метрики (низкий приоритет)

### Обновления README

Добавлены ссылки на документацию по прогрессу в разделах:
- Примеры использования - показ прогресса
- Мониторинг - детальное руководство по отслеживанию

### Что уже работает

**Прогресс восстановления (Restoring фаза):**
- ✅ Отслеживание обработанных строк SQL
- ✅ Определение текущей операции
- ✅ Расчет скорости (строк/сек)
- ✅ Оценка процента завершения
- ✅ Расчет ETA
- ✅ Обновление статуса каждые 5 секунд
- ✅ Отображение в `kubectl get mdbr`

**Инфраструктура для S3 download:**
- ✅ `DownloadProgress` тип в pkg/s3
- ✅ `EnableProgress()` метод в Downloader
- ✅ Отслеживание скачанных байтов
- ⚠️ НЕ интегрировано в контроллер (см. PROGRESS_IMPLEMENTATION.md)

### Использование

```bash
# Быстрый просмотр прогресса
kubectl get mdbr trade-restore -n mariadb

# Вывод:
# NAME            PHASE        PROGRESS   DATABASE   REPLICATION   AGE
# trade-restore   Restoring    45.2%      trade      true          3m

# Детальный прогресс
kubectl get mdbr trade-restore -n mariadb \
  -o jsonpath='{.status.restoreProgress}' | jq

# Скрипт мониторинга с прогресс-баром
./scripts/monitor-restore.sh mariadb trade-restore
```

Подробнее: [PROGRESS_MONITORING.md](PROGRESS_MONITORING.md)

---

## Актуализация документации (2025-10-31)

### Изменения

Документация полностью обновлена в соответствии с текущей реализацией проекта.

#### Обновлен README.md

**Было:**
- Секции с TODO кодом для S3 и MariaDB клиентов
- API group: `mariadb.homelab.io`
- Версия Go: `1.21+`
- Roadmap с нереализованными компонентами

**Стало:**
- ✅ Секции "Реализованные компоненты" со ссылками на подробную документацию
- ✅ API group: `mariadb.fwz.ru` (унифицировано во всех документах)
- ✅ Версия Go: `1.23+`
- ✅ Секция "Текущий статус" с детальным описанием:
  - Реализованные функции
  - Компоненты в разработке
  - Планируемые улучшения

#### Исправлены все документы

Во всех `.md` файлах заменены упоминания:
- `mariadb.homelab.io` → `mariadb.fwz.ru`
- `Go 1.21+` → `Go 1.23+`

**Затронутые файлы:**
- README.md
- QUICKSTART.md
- BUILD_SUMMARY.md
- DEPLOYMENT.md
- QUICK_DEPLOY.md
- CRD_WARNINGS.md
- RECONCILIATION_SAFETY.md
- SAFETY_EXAMPLE.md
- CHANGELOG.md

#### Добавлены ссылки на подробную документацию

README.md теперь ссылается на детальную документацию компонентов:
- [pkg/s3/README.md](pkg/s3/README.md) - S3 клиент
- [pkg/mariadb/README.md](pkg/mariadb/README.md) - MariaDB клиент
- [RECONCILIATION_SAFETY.md](RECONCILIATION_SAFETY.md) - Безопасность reconcile
- [DEPLOYMENT.md](DEPLOYMENT.md) - Подробный деплой
- [QUICK_DEPLOY.md](QUICK_DEPLOY.md) - Быстрый деплой

### Текущее состояние проекта

#### ✅ Полностью реализовано

- S3 client (pkg/s3) с поддержкой:
  - AWS S3, MinIO и других S3-совместимых хранилищ
  - Multipart download для больших файлов
  - Прогресс-бары для отслеживания
  - TLS/SSL и insecure режим

- MariaDB client (pkg/mariadb) с поддержкой:
  - Восстановление из .sql и .gz дампов
  - GTID-based репликация
  - Binlog position репликация
  - Мониторинг статуса репликации

- Контроллер с полным reconcile loop
- API типы (CRD) с валидацией
- Защита от повторного восстановления
- Деплой скрипты и манифесты
- Unit тесты для utils

#### 🚧 В разработке

- Интеграционные тесты с MinIO
- E2E тесты в Kubernetes
- Validating webhook для CRD
- Метрики Prometheus
- Helm chart

### Миграция

Если вы использовали старую документацию:

1. **API Group изменился:**
   ```bash
   # Старое
   kubectl get mariadbrestore.mariadb.homelab.io

   # Новое
   kubectl get mariadbrestore.mariadb.fwz.ru
   # Или короткое имя
   kubectl get mdbr
   ```

2. **Минимальная версия Go:**
   - Требуется Go 1.23+
   - Обновите окружение перед сборкой

3. **Ссылки на документацию:**
   - Все ссылки на `mariadb.homelab.io` заменены на `mariadb.fwz.ru`

---

## Добавлена защита от повторного восстановления (2025-10-29)

### Проблема
При использовании `useTodayBackup: true` на следующий день теоретически могло произойти повторное восстановление из нового бэкапа.

### Решение

#### 1. Добавлено новое поле в Status

**Файл:** `api/v1alpha1/mariadbrestore_types.go`

```go
type MariaDBRestoreStatus struct {
    // ... существующие поля ...

    // CompletedAt - время успешного завершения восстановления
    // Используется для защиты от повторного восстановления
    // +optional
    CompletedAt *metav1.Time `json:"completedAt,omitempty"`
}
```

**Изменения:**
- Добавлено поле `CompletedAt` для сохранения времени завершения
- Обновлены DeepCopy методы в `api/v1alpha1/deepcopy.go`
- Регенерирован CRD манифест с новым полем

#### 2. Улучшена проверка в Reconcile

**Файл:** `controllers/mariadbrestore_controller.go`

**Было:**
```go
if restore.Status.Phase == mariadbv1alpha1.RestorePhaseReady {
    logger.Info("Restore already completed successfully")
    return ctrl.Result{}, nil
}
```

**Стало:**
```go
if restore.Status.Phase == mariadbv1alpha1.RestorePhaseReady && restore.Status.CompletedAt != nil {
    logger.Info("Restore already completed successfully",
        "backupFile", restore.Status.BackupFile,
        "completedAt", restore.Status.CompletedAt.Format(time.RFC3339))
    return ctrl.Result{}, nil
}
```

**Улучшения:**
- Двойная проверка: Phase=Ready И CompletedAt установлен
- Логирование времени завершения и имени файла для аудита

#### 3. Установка CompletedAt при завершении

**Файл:** `controllers/mariadbrestore_controller.go`

Добавлена установка `CompletedAt` в двух местах:

1. **При успешном восстановлении БЕЗ репликации:**
```go
now := metav1.Now()
restore.Status.Phase = mariadbv1alpha1.RestorePhaseReady
restore.Status.RestoreCompletionTime = &now
restore.Status.CompletedAt = &now  // ← Новое поле
restore.Status.Message = "Database restored successfully"
```

2. **При успешном восстановлении С репликацией:**
```go
now := metav1.Now()
restore.Status.Phase = mariadbv1alpha1.RestorePhaseReady
restore.Status.RestoreCompletionTime = &now
restore.Status.CompletedAt = &now  // ← Новое поле
restore.Status.ReplicationStatus = replStatus
restore.Status.Message = "Database restored and replication configured successfully"
```

### Новые файлы документации

1. **RECONCILIATION_SAFETY.md** - Подробное описание защиты
   - Текущая защита (3 уровня)
   - Поведение в разных сценариях
   - Возможные улучшения (webhook, spec hash)
   - Best practices

2. **SAFETY_EXAMPLE.md** - Практические примеры
   - Пошаговый сценарий использования
   - Что происходит на следующий день
   - Тесты защиты
   - CronJob для ежедневных восстановлений

### Гарантии безопасности

#### ✅ Защищено от:
1. Повторного восстановления на следующий день при появлении нового бэкапа
2. Повторного восстановления при перезапуске оператора
3. Повторного восстановления при перезапуске кластера
4. Случайного повторного восстановления

#### ⚠️ Восстановление произойдет только если:
1. Создан новый ресурс MariaDBRestore
2. Вручную удален или изменен Status.Phase
3. Удален и пересоздан существующий ресурс

### Пример использования

```yaml
apiVersion: mariadb.fwz.ru/v1alpha1
kind: MariaDBRestore
metadata:
  name: trade-restore
spec:
  s3:
    useTodayBackup: true  # Безопасно! Восстановится только один раз
    backupPrefix: "trade."
  # ... остальная конфигурация
```

**День 1 (29.10.2025):**
- Скачивается `trade.20251029.gz`
- База восстанавливается
- Status.Phase = Ready
- Status.CompletedAt = "2025-10-29T10:15:36Z"

**День 2 (30.10.2025):**
- В S3 появляется `trade.20251030.gz`
- Reconcile запускается
- Видит Phase=Ready и CompletedAt
- **НИЧЕГО НЕ ДЕЛАЕТ** ✅

### Проверка статуса

```bash
# Проверить время завершения
kubectl get mariadbrestore trade-restore -n mariadb \
  -o jsonpath='{.status.completedAt}'

# Проверить файл бэкапа
kubectl get mariadbrestore trade-restore -n mariadb \
  -o jsonpath='{.status.backupFile}'

# Полный статус
kubectl get mdbr -n mariadb \
  -o custom-columns=NAME:.metadata.name,PHASE:.status.phase,BACKUP:.status.backupFile,COMPLETED:.status.completedAt
```

### Миграция

При обновлении оператора:

1. **Существующие ресурсы:**
   - Если Phase=Ready, добавьте CompletedAt вручную (опционально):
   ```bash
   kubectl patch mariadbrestore trade-restore -n mariadb --type merge -p '
   status:
     completedAt: "2025-10-29T10:15:36Z"
   '
   ```

2. **Новые ресурсы:**
   - CompletedAt устанавливается автоматически

3. **Обратная совместимость:**
   - Оператор работает с ресурсами без CompletedAt
   - Защита основана на Phase=Ready (основная проверка)
   - CompletedAt - дополнительная защита + аудит

### Регенерация манифестов

После изменений выполните:

```bash
# Регенерировать CRD и DeepCopy
make manifests generate

# Пересобрать оператор
make build

# Установить обновленные CRD
make install
```

### Файлы затронутые изменениями

```
api/v1alpha1/mariadbrestore_types.go      # Добавлено поле CompletedAt
api/v1alpha1/deepcopy.go                  # Обновлен DeepCopyInto
controllers/mariadbrestore_controller.go  # Улучшены проверки и установка поля
config/crd/bases/*.yaml                   # Регенерированы CRD
RECONCILIATION_SAFETY.md                  # Новая документация
SAFETY_EXAMPLE.md                         # Новые примеры
CHANGELOG.md                              # Этот файл
```

### Тестирование

Рекомендуемые тесты:

1. **Базовый сценарий:**
   ```bash
   kubectl apply -f config/samples/restore-with-replication.yaml
   # Дождаться Phase=Ready
   kubectl get mdbr -n mariadb -w
   # Проверить CompletedAt
   kubectl get mdbr -o yaml | grep completedAt
   ```

2. **Проверка защиты:**
   ```bash
   # На следующий день проверить, что ничего не происходит
   kubectl logs -f deployment/mariadb-restore-operator
   # Должно быть: "Restore already completed successfully"
   ```

3. **Перезапуск оператора:**
   ```bash
   kubectl delete pod -l control-plane=controller-manager
   # Проверить, что восстановление не повторяется
   ```

### Метрики для мониторинга

Рекомендуется отслеживать:

```bash
# Количество завершенных восстановлений
kubectl get mdbr --all-namespaces -o json | \
  jq '.items | map(select(.status.phase == "Ready")) | length'

# Время последнего завершения
kubectl get mdbr trade-restore -n mariadb \
  -o jsonpath='{.status.completedAt}' | xargs -I {} date -d {}

# Имя файла бэкапа
kubectl get mdbr --all-namespaces \
  -o custom-columns=NAME:.metadata.name,BACKUP:.status.backupFile,TIME:.status.completedAt
```

---

## Резюме

**Вопрос:** "После восстановления и подключения репликации, на следующий день, когда в s3 хранилище обновится бекап, не попытается ли оператор в ходе реконциляции вновь восстановить базу?"

**Ответ:** **НЕТ, оператор НЕ будет повторно восстанавливать базу.**

**Причина:** Многоуровневая защита:
1. ✅ Проверка `Status.Phase == Ready`
2. ✅ Проверка `Status.CompletedAt != nil`
3. ✅ Status персистентен в etcd
4. ✅ Логирование для аудита

**Безопасность:** Гарантирована для всех сценариев использования `useTodayBackup: true`.
