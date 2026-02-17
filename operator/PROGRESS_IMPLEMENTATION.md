# Реализация прогресс-бара - Техническая документация

Этот документ описывает, как реализован прогресс-бар в MariaDB Restore Operator и как его можно улучшить.

## Текущая реализация

### ✅ Что уже реализовано

#### 1. CRD типы (api/v1alpha1/mariadbrestore_types.go)

```go
// RestoreProgressStatus содержит детальную информацию о прогрессе восстановления
type RestoreProgressStatus struct {
    ProcessedLines         int64       `json:"processedLines,omitempty"`
    TotalLines             int64       `json:"totalLines,omitempty"`
    PercentComplete        float64     `json:"percentComplete,omitempty"`
    CurrentOperation       string      `json:"currentOperation,omitempty"`
    LinesPerSecond         float64     `json:"linesPerSecond,omitempty"`
    EstimatedTimeRemaining int64       `json:"estimatedTimeRemaining,omitempty"`
    LastUpdateTime         *metav1.Time `json:"lastUpdateTime,omitempty"`
}

// MariaDBRestoreStatus
type MariaDBRestoreStatus struct {
    Phase                  RestorePhase            `json:"phase,omitempty"`
    BackupFile             string                  `json:"backupFile,omitempty"`
    BackupSize             string                  `json:"backupSize,omitempty"`
    RestoreProgress        *RestoreProgressStatus  `json:"restoreProgress,omitempty"`
    // ... другие поля
}
```

**Kubectl printer columns:**
```go
// +kubebuilder:printcolumn:name="Progress",type=string,JSONPath=`.status.restoreProgress.percentComplete`,format="%.1f%%"
```

#### 2. MariaDB Restorer прогресс (pkg/mariadb/)

**Типы (types.go:235-254):**
```go
type RestoreProgress struct {
    TotalLines       int64
    ProcessedLines   int64
    Percentage       float64
    StartTime        time.Time
    LinesPerSecond   float64
    CurrentOperation string
}
```

**Включение прогресса (restore.go:36-41):**
```go
func (r *Restorer) EnableProgress() chan RestoreProgress {
    r.enableProgress = true
    r.progressChan = make(chan RestoreProgress, 10)
    return r.progressChan
}
```

Прогресс отправляется в канал во время восстановления и отслеживает:
- Обработанные строки SQL
- Текущую операцию (CREATE TABLE, INSERT, CREATE INDEX)
- Скорость обработки

#### 3. S3 Downloader прогресс (pkg/s3/)

**Типы (types.go:61-77):**
```go
type DownloadProgress struct {
    TotalBytes      int64
    DownloadedBytes int64
    Percentage      float64
    StartTime       time.Time
    BytesPerSecond  float64
}
```

**Включение прогресса (downloader.go:39-44):**
```go
func (d *Downloader) EnableProgress() chan DownloadProgress {
    d.enableProgress = true
    d.progressChan = make(chan DownloadProgress, 10)
    return d.progressChan
}
```

#### 4. Контроллер - обновление прогресса

**Для восстановления (controllers/mariadbrestore_controller.go:382-426):**

```go
// Включаем отслеживание прогресса
progressChan := restorer.EnableProgress()

// Запускаем горутину для обновления прогресса
progressDone := make(chan struct{})
go func() {
    defer close(progressDone)
    ticker := time.NewTicker(5 * time.Second) // Обновляем статус каждые 5 секунд
    defer ticker.Stop()

    var lastProgress mariadb.RestoreProgress
    for {
        select {
        case progress, ok := <-progressChan:
            if !ok {
                // Канал закрыт, восстановление завершено
                return
            }
            lastProgress = progress

        case <-ticker.C:
            // Обновляем статус с последним известным прогрессом
            if lastProgress.ProcessedLines > 0 {
                r.updateRestoreProgress(ctx, restore, &lastProgress)
            }

        case <-ctx.Done():
            return
        }
    }
}()
```

**Метод updateRestoreProgress (controllers/mariadbrestore_controller.go:456-543):**

```go
func (r *MariaDBRestoreReconciler) updateRestoreProgress(
    ctx context.Context,
    restore *mariadbv1alpha1.MariaDBRestore,
    progress *mariadb.RestoreProgress,
) {
    // Получаем текущий объект
    current := &mariadbv1alpha1.MariaDBRestore{}
    if err := r.Get(ctx, client.ObjectKeyFromObject(restore), current); err != nil {
        return
    }

    // Рассчитываем процент и ETA
    var etaSeconds int64
    var percentComplete float64

    if progress.LinesPerSecond > 0 {
        elapsed := time.Since(progress.StartTime).Seconds()
        if elapsed > 60 {
            etaSeconds = int64(elapsed * 0.2)  // Примерная оценка
        }
    }

    // Оценка процента на основе типа операции
    if progress.CurrentOperation == "INSERT" {
        percentComplete = 30.0
        if progress.ProcessedLines > 10000 {
            percentComplete = 50.0
        }
        if progress.ProcessedLines > 50000 {
            percentComplete = 70.0
        }
    } else if progress.CurrentOperation == "CREATE INDEX" {
        percentComplete = 85.0
    } else if progress.CurrentOperation == "CREATE TABLE" {
        percentComplete = 10.0
    }

    // Обновляем статус
    now := metav1.Now()
    current.Status.RestoreProgress = &mariadbv1alpha1.RestoreProgressStatus{
        ProcessedLines:         progress.ProcessedLines,
        PercentComplete:        percentComplete,
        CurrentOperation:       progress.CurrentOperation,
        LinesPerSecond:         progress.LinesPerSecond,
        EstimatedTimeRemaining: etaSeconds,
        LastUpdateTime:         &now,
    }

    current.Status.Message = fmt.Sprintf(
        "Restoring: %.1f%% complete, %d lines processed (%.0f lines/sec), operation: %s",
        percentComplete,
        progress.ProcessedLines,
        progress.LinesPerSecond,
        progress.CurrentOperation,
    )

    if etaSeconds > 0 {
        etaMinutes := etaSeconds / 60
        current.Status.Message += fmt.Sprintf(", ETA: ~%d min", etaMinutes)
    }

    // Обновляем статус в k8s
    if err := r.Status().Update(ctx, current); err != nil {
        logger.Error(err, "Failed to update restore progress status")
    }
}
```

## ⚠️ Что НЕ реализовано

### 1. Прогресс для S3 download в контроллере

Хотя `pkg/s3/downloader.go` поддерживает прогресс, контроллер его **не использует**.

**Текущий код (controllers/mariadbrestore_controller.go:250-336):**

```go
func (r *MariaDBRestoreReconciler) downloadBackup(...) (...) {
    // ...
    downloader := s3.NewDownloader(s3Client)

    // ⚠️ EnableProgress() НЕ вызывается
    // ⚠️ Прогресс НЕ отслеживается

    if err := downloader.Download(ctx, opts); err != nil {
        return "", "", 0, fmt.Errorf("failed to download backup: %w", err)
    }

    return fileInfo.Key, destPath, fileInfo.Size, nil
}
```

### 2. Поле для S3 download прогресса в CRD

В `MariaDBRestoreStatus` нет поля для прогресса скачивания.

## 🔧 Рекомендации по улучшению

### Улучшение 1: Добавить S3 download прогресс

#### Шаг 1: Добавить поле в CRD

**Файл:** `api/v1alpha1/mariadbrestore_types.go`

```go
// DownloadProgressStatus содержит информацию о прогрессе скачивания
type DownloadProgressStatus struct {
    // DownloadedBytes - количество скачанных байтов
    // +optional
    DownloadedBytes int64 `json:"downloadedBytes,omitempty"`

    // TotalBytes - общий размер файла
    // +optional
    TotalBytes int64 `json:"totalBytes,omitempty"`

    // PercentComplete - процент завершения (0-100)
    // +optional
    // +kubebuilder:validation:Type=number
    PercentComplete float64 `json:"percentComplete,omitempty"`

    // BytesPerSecond - скорость скачивания (байт/сек)
    // +optional
    // +kubebuilder:validation:Type=number
    BytesPerSecond float64 `json:"bytesPerSecond,omitempty"`

    // EstimatedTimeRemaining - примерное оставшееся время в секундах
    // +optional
    EstimatedTimeRemaining int64 `json:"estimatedTimeRemaining,omitempty"`

    // LastUpdateTime - время последнего обновления
    // +optional
    LastUpdateTime *metav1.Time `json:"lastUpdateTime,omitempty"`
}

// MariaDBRestoreStatus
type MariaDBRestoreStatus struct {
    // ... существующие поля ...

    // DownloadProgress - информация о прогрессе скачивания
    // +optional
    DownloadProgress *DownloadProgressStatus `json:"downloadProgress,omitempty"`
}
```

После изменений:
```bash
make manifests generate
make install
```

#### Шаг 2: Обновить контроллер

**Файл:** `controllers/mariadbrestore_controller.go`

Добавить метод для обновления прогресса скачивания:

```go
// updateDownloadProgress - обновляет статус с информацией о прогрессе скачивания
func (r *MariaDBRestoreReconciler) updateDownloadProgress(
    ctx context.Context,
    restore *mariadbv1alpha1.MariaDBRestore,
    progress *s3.DownloadProgress,
) {
    logger := log.FromContext(ctx)

    // Получаем текущий объект для обновления
    current := &mariadbv1alpha1.MariaDBRestore{}
    if err := r.Get(ctx, client.ObjectKeyFromObject(restore), current); err != nil {
        logger.Error(err, "Failed to get current MariaDBRestore for download progress update")
        return
    }

    // Рассчитываем ETA
    var etaSeconds int64
    if progress.BytesPerSecond > 0 {
        remaining := progress.TotalBytes - progress.DownloadedBytes
        etaSeconds = int64(float64(remaining) / progress.BytesPerSecond)
    }

    // Создаем или обновляем DownloadProgress
    now := metav1.Now()
    current.Status.DownloadProgress = &mariadbv1alpha1.DownloadProgressStatus{
        DownloadedBytes:        progress.DownloadedBytes,
        TotalBytes:             progress.TotalBytes,
        PercentComplete:        progress.Percentage,
        BytesPerSecond:         progress.BytesPerSecond,
        EstimatedTimeRemaining: etaSeconds,
        LastUpdateTime:         &now,
    }

    // Обновляем сообщение
    current.Status.Message = fmt.Sprintf(
        "Downloading: %.1f%% complete, %s / %s (%s/sec)",
        progress.Percentage,
        s3.FormatBytes(progress.DownloadedBytes),
        s3.FormatBytes(progress.TotalBytes),
        s3.FormatSpeed(progress.BytesPerSecond),
    )

    if etaSeconds > 0 {
        etaMinutes := etaSeconds / 60
        current.Status.Message += fmt.Sprintf(", ETA: ~%d min", etaMinutes)
    }

    // Обновляем статус
    if err := r.Status().Update(ctx, current); err != nil {
        logger.Error(err, "Failed to update download progress status")
    }
}
```

Изменить метод `downloadBackup`:

```go
func (r *MariaDBRestoreReconciler) downloadBackup(
    ctx context.Context,
    restore *mariadbv1alpha1.MariaDBRestore,
) (string, string, int64, error) {
    logger := log.FromContext(ctx)

    // ... получение credentials и создание клиента ...

    // Создаем downloader
    downloader := s3.NewDownloader(s3Client)

    // ✅ Включаем отслеживание прогресса
    progressChan := downloader.EnableProgress()

    // ✅ Запускаем горутину для обновления прогресса
    progressDone := make(chan struct{})
    go func() {
        defer close(progressDone)
        ticker := time.NewTicker(2 * time.Second) // Обновляем каждые 2 секунды
        defer ticker.Stop()

        var lastProgress s3.DownloadProgress
        for {
            select {
            case progress, ok := <-progressChan:
                if !ok {
                    return
                }
                lastProgress = progress

            case <-ticker.C:
                if lastProgress.DownloadedBytes > 0 {
                    r.updateDownloadProgress(ctx, restore, &lastProgress)
                }

            case <-ctx.Done():
                return
            }
        }
    }()

    // ... остальной код скачивания ...

    // ✅ Дожидаемся завершения прогресса
    <-progressDone

    return fileInfo.Key, destPath, fileInfo.Size, nil
}
```

### Улучшение 2: Более точная оценка прогресса восстановления

Текущая реализация использует эмпирические оценки. Можно улучшить:

#### Вариант A: Предварительный подсчет строк

Добавить фазу подсчета строк перед восстановлением:

```go
// countDumpLines подсчитывает количество строк в дампе
func countDumpLines(ctx context.Context, dumpPath string) (int64, error) {
    // Открываем файл (с учетом gzip)
    // Быстро подсчитываем строки
    // Возвращаем количество
}
```

Затем использовать для точного процента:
```go
percentComplete = float64(processedLines) / float64(totalLines) * 100
```

**Минусы:** Увеличивает время восстановления на ~10-20%.

#### Вариант B: Использование размера файла

Отслеживать позицию чтения в файле:

```go
type RestoreProgress struct {
    // ... существующие поля ...
    FilePosition int64  // Текущая позиция в файле
    FileSize     int64  // Общий размер файла
}

// Расчет процента
percentComplete = float64(filePosition) / float64(fileSize) * 100
```

**Плюсы:** Точнее и без дополнительного времени.
**Минусы:** Для gzip файлов сложнее реализовать.

#### Вариант C: Улучшенная эмпирика

Использовать более сложную формулу на основе:
- Типа операции и её ожидаемой длительности
- Статистики по предыдущим восстановлениям
- Размера базы данных

```go
func estimateProgress(operation string, lines int64, elapsed time.Duration) float64 {
    // Эмпирические веса для операций
    weights := map[string]float64{
        "CREATE TABLE": 0.05,   // 5% времени
        "INSERT":       0.75,   // 75% времени
        "CREATE INDEX": 0.15,   // 15% времени
        "ALTER TABLE":  0.05,   // 5% времени
    }

    // Более сложная логика оценки
    // ...
}
```

### Улучшение 3: Дополнительные метрики

Добавить в Status:

```go
type MariaDBRestoreStatus struct {
    // ... существующие поля ...

    // Metrics - дополнительные метрики
    // +optional
    Metrics *RestoreMetrics `json:"metrics,omitempty"`
}

type RestoreMetrics struct {
    // TablesCreated - количество созданных таблиц
    TablesCreated int `json:"tablesCreated,omitempty"`

    // RowsInserted - количество вставленных строк
    RowsInserted int64 `json:"rowsInserted,omitempty"`

    // IndexesCreated - количество созданных индексов
    IndexesCreated int `json:"indexesCreated,omitempty"`

    // AverageInsertSpeed - средняя скорость вставки (строк/сек)
    AverageInsertSpeed float64 `json:"averageInsertSpeed,omitempty"`

    // PeakInsertSpeed - пиковая скорость вставки
    PeakInsertSpeed float64 `json:"peakInsertSpeed,omitempty"`
}
```

## 📋 План внедрения

### Этап 1: S3 Download прогресс (высокий приоритет)

1. Добавить `DownloadProgressStatus` в CRD
2. Добавить метод `updateDownloadProgress` в контроллер
3. Интегрировать в метод `downloadBackup`
4. Регенерировать CRD манифесты
5. Обновить документацию

**Время:** 2-3 часа
**Файлы:**
- `api/v1alpha1/mariadbrestore_types.go`
- `controllers/mariadbrestore_controller.go`
- `PROGRESS_MONITORING.md`

### Этап 2: Улучшение точности ETA (средний приоритет)

1. Реализовать Вариант B (использование позиции в файле)
2. Добавить статистику по типам операций
3. Улучшить алгоритм расчета ETA

**Время:** 4-6 часов

### Этап 3: Дополнительные метрики (низкий приоритет)

1. Добавить `RestoreMetrics` в CRD
2. Собирать метрики во время восстановления
3. Добавить Prometheus метрики

**Время:** 6-8 часов

## 🧪 Тестирование

### Тест 1: Проверка прогресса восстановления

```bash
# Создать restore
kubectl apply -f config/samples/restore-with-replication.yaml

# Следить за прогрессом
watch -n 1 'kubectl get mdbr trade-restore -n mariadb -o jsonpath="{.status.restoreProgress}"'

# Проверить, что:
# - percentComplete увеличивается от 0 до 100
# - linesPerSecond > 0
# - currentOperation меняется (CREATE TABLE -> INSERT -> CREATE INDEX)
# - estimatedTimeRemaining уменьшается
```

### Тест 2: Проверка прогресса скачивания (после реализации)

```bash
# Создать restore с большим файлом
kubectl apply -f test/large-backup-restore.yaml

# Следить за прогрессом скачивания
watch -n 1 'kubectl get mdbr large-restore -n mariadb -o jsonpath="{.status.downloadProgress}"'

# Проверить, что:
# - percentComplete увеличивается
# - bytesPerSecond > 0
# - estimatedTimeRemaining уменьшается
```

## См. также

- [PROGRESS_MONITORING.md](PROGRESS_MONITORING.md) - Руководство пользователя
- [README.md](README.md) - Общая документация
- [pkg/s3/README.md](pkg/s3/README.md) - S3 клиент
- [pkg/mariadb/README.md](pkg/mariadb/README.md) - MariaDB клиент
