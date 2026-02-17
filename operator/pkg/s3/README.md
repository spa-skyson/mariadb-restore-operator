# S3 Client Package

Пакет для работы с S3-совместимыми хранилищами (AWS S3, MinIO, и другие).

## Возможности

✅ Подключение к любым S3-совместимым хранилищам
✅ Скачивание файлов с прогресс-баром
✅ Автоматическое определение имени файла по дате
✅ Поиск последнего бэкапа
✅ Multipart download для больших файлов
✅ Поддержка TLS/SSL и insecure режима
✅ Типизированные ошибки
✅ Unit тесты

## Установка

```go
import "github.com/spa-skyson/mariadb-restore-operator/pkg/s3"
```

## Использование

### Создание клиента

```go
package main

import (
    "context"
    "github.com/spa-skyson/mariadb-restore-operator/pkg/s3"
)

func main() {
    ctx := context.Background()

    // Конфигурация S3
    cfg := &s3.Config{
        Endpoint:        "s3.home.fwz.ru",
        Region:          "ru-1",
        AccessKeyID:     "your-access-key",
        SecretAccessKey: "your-secret-key",
        UseSSL:          true,
        InsecureSkipVerify: false, // true для самоподписанных сертификатов
    }

    // Создание клиента
    client, err := s3.NewClient(ctx, cfg)
    if err != nil {
        panic(err)
    }
}
```

### Проверка существования файла

```go
exists, err := client.ObjectExists(ctx, "my-bucket", "trade.20251029.gz")
if err != nil {
    log.Fatal(err)
}

if exists {
    fmt.Println("File exists!")
}
```

### Получение информации о файле

```go
fileInfo, err := client.HeadObject(ctx, "my-bucket", "trade.20251029.gz")
if err != nil {
    log.Fatal(err)
}

fmt.Printf("File size: %s\n", s3.FormatBytes(fileInfo.Size))
fmt.Printf("Last modified: %s\n", fileInfo.LastModified)
```

### Скачивание файла

```go
// Создаем downloader
downloader := s3.NewDownloader(client)

// Опции скачивания
opts := &s3.DownloadOptions{
    Bucket:          "my-bucket",
    Key:             "trade.20251029.gz",
    DestinationPath: "/tmp/backup.sql.gz",
    BufferSize:      10 * 1024 * 1024, // 10 MB
}

// Скачиваем файл
err := downloader.Download(ctx, opts)
if err != nil {
    log.Fatal(err)
}

fmt.Println("Download completed!")
```

### Скачивание с прогресс-баром

```go
downloader := s3.NewDownloader(client)

// Включаем отслеживание прогресса
progressChan := downloader.EnableProgress()

// Запускаем скачивание в горутине
go func() {
    opts := &s3.DownloadOptions{
        Bucket:          "my-bucket",
        Key:             "trade.20251029.gz",
        DestinationPath: "/tmp/backup.sql.gz",
    }

    err := downloader.Download(ctx, opts)
    if err != nil {
        log.Fatal(err)
    }
}()

// Отображаем прогресс
for progress := range progressChan {
    fmt.Printf("\r%s", s3.FormatProgress(&progress))
}
fmt.Println("\nDownload completed!")
```

### Автоматическое определение файла по дате

```go
// Скачать бэкап за сегодняшний день
spec := &s3.BackupFileSpec{
    Prefix:       "trade.",
    UseTodayDate: true,
    Extension:    ".gz",
}

downloader := s3.NewDownloader(client)
fileInfo, err := downloader.DownloadBackup(ctx, "my-bucket", spec, "/tmp/backup.sql.gz")
if err != nil {
    log.Fatal(err)
}

fmt.Printf("Downloaded: %s (%s)\n", fileInfo.Key, s3.FormatBytes(fileInfo.Size))
```

### Скачивание бэкапа за конкретную дату

```go
spec := &s3.BackupFileSpec{
    Prefix:       "trade.",
    UseTodayDate: false,
    Date:         time.Date(2025, 10, 2, 0, 0, 0, 0, time.UTC),
    Extension:    ".gz",
}

fileInfo, err := downloader.DownloadBackup(ctx, "my-bucket", spec, "/tmp/backup.sql.gz")
if err != nil {
    log.Fatal(err)
}
```

### Поиск и скачивание последнего бэкапа

```go
downloader := s3.NewDownloader(client)

fileInfo, err := downloader.DownloadLatestBackup(
    ctx,
    "my-bucket",
    "trade.", // префикс
    "/tmp/latest-backup.sql.gz",
)
if err != nil {
    log.Fatal(err)
}

fmt.Printf("Downloaded latest backup: %s\n", fileInfo.Key)
fmt.Printf("Last modified: %s\n", fileInfo.LastModified)
```

### Список файлов в bucket

```go
files, err := client.ListObjects(ctx, "my-bucket", "trade.", 100)
if err != nil {
    log.Fatal(err)
}

fmt.Println("Available backups:")
for _, file := range files {
    fmt.Printf("  %s - %s (%s)\n",
        file.Key,
        file.LastModified.Format("2006-01-02 15:04:05"),
        s3.FormatBytes(file.Size),
    )
}
```

## Вспомогательные функции

### Форматирование размера

```go
size := int64(2560 * 1024 * 1024) // 2.5 GB
formatted := s3.FormatBytes(size)
fmt.Println(formatted) // "2.5 GiB"
```

### Форматирование скорости

```go
speed := 10.5 * 1024 * 1024 // 10.5 MB/s
formatted := s3.FormatSpeed(speed)
fmt.Println(formatted) // "10.5 MiB/s"
```

### Форматирование времени

```go
duration := 2*time.Minute + 30*time.Second
formatted := s3.FormatDuration(duration)
fmt.Println(formatted) // "2m30s"
```

### Вычисление ETA

```go
totalBytes := int64(1000 * 1024 * 1024)      // 1 GB
downloadedBytes := int64(250 * 1024 * 1024)  // 250 MB
speed := 10.0 * 1024 * 1024                   // 10 MB/s

eta := s3.CalculateETA(totalBytes, downloadedBytes, speed)
fmt.Printf("ETA: %s\n", s3.FormatDuration(eta)) // "ETA: 1m15s"
```

### Парсинг имени файла

```go
fileName := "trade.20251029.gz"
date, err := s3.ParseBackupFileName(fileName, "trade.", ".gz")
if err != nil {
    log.Fatal(err)
}

fmt.Println(date.Format("2006-01-02")) // "2025-10-29"
```

### Генерация имени файла

```go
date := time.Date(2025, 10, 29, 0, 0, 0, 0, time.UTC)
fileName := s3.GenerateBackupFileName("trade.", date, ".gz")
fmt.Println(fileName) // "trade.20251029.gz"
```

### Валидация имени файла

```go
isValid := s3.IsValidBackupFileName("trade.20251029.gz", "trade.", ".gz")
fmt.Println(isValid) // true

isValid = s3.IsValidBackupFileName("wrong.20251029.gz", "trade.", ".gz")
fmt.Println(isValid) // false
```

## Использование в контроллере

```go
package controllers

import (
    "context"
    "fmt"

    "github.com/spa-skyson/mariadb-restore-operator/pkg/s3"
    mariadbv1alpha1 "github.com/spa-skyson/mariadb-restore-operator/api/v1alpha1"
)

func (r *MariaDBRestoreReconciler) downloadBackup(
    ctx context.Context,
    restore *mariadbv1alpha1.MariaDBRestore,
) (string, error) {
    // Получаем credentials из секрета
    accessKey, secretKey, err := r.getS3Credentials(ctx, restore)
    if err != nil {
        return "", err
    }

    // Создаем S3 клиент
    cfg := &s3.Config{
        Endpoint:           restore.Spec.S3.Endpoint,
        Region:            restore.Spec.S3.Region,
        AccessKeyID:       accessKey,
        SecretAccessKey:   secretKey,
        UseSSL:            restore.Spec.S3.TLS != nil && restore.Spec.S3.TLS.Enabled,
        InsecureSkipVerify: restore.Spec.S3.TLS != nil && restore.Spec.S3.TLS.InsecureSkipVerify,
    }

    client, err := s3.NewClient(ctx, cfg)
    if err != nil {
        return "", fmt.Errorf("failed to create S3 client: %w", err)
    }

    // Создаем downloader
    downloader := s3.NewDownloader(client)

    // Формируем спецификацию файла
    spec := &s3.BackupFileSpec{
        Prefix:       restore.Spec.S3.BackupPrefix,
        UseTodayDate: restore.Spec.S3.UseTodayBackup,
        Extension:    ".gz",
    }

    // Скачиваем бэкап
    destPath := "/tmp/backup.sql.gz"
    fileInfo, err := downloader.DownloadBackup(
        ctx,
        restore.Spec.S3.Bucket,
        spec,
        destPath,
    )
    if err != nil {
        return "", fmt.Errorf("failed to download backup: %w", err)
    }

    // Обновляем статус
    restore.Status.BackupFile = fileInfo.Key
    restore.Status.BackupSize = s3.FormatBytes(fileInfo.Size)

    return destPath, nil
}
```

## Тестирование

Запуск тестов:

```bash
cd operator/pkg/s3
go test -v
```

Запуск с coverage:

```bash
go test -v -cover -coverprofile=coverage.out
go tool cover -html=coverage.out
```

## Структура пакета

```
pkg/s3/
├── client.go          # S3 клиент
├── client_test.go     # (TODO) Тесты для клиента
├── downloader.go      # Логика скачивания
├── downloader_test.go # (TODO) Тесты для downloader
├── types.go           # Типы данных
├── types_test.go      # Тесты для типов
├── utils.go           # Вспомогательные функции
├── utils_test.go      # Тесты для утилит
└── README.md          # Этот файл
```

## Примеры ошибок

```go
// Файл не найден
_, err := client.HeadObject(ctx, "bucket", "nonexistent.gz")
// Error: failed to head object bucket/nonexistent.gz: NoSuchKey

// Неверные credentials
client, err := s3.NewClient(ctx, &s3.Config{
    Endpoint:        "s3.home.fwz.ru",
    Region:          "ru-1",
    AccessKeyID:     "wrong",
    SecretAccessKey: "wrong",
})
// Ошибка при первом запросе: Access Denied

// Отсутствующий параметр
err := validateDownloadOptions(&s3.DownloadOptions{
    Bucket: "bucket",
    // Key отсутствует
    DestinationPath: "/tmp/file",
})
// Error: invalid download options: key is required
```

## Best Practices

1. **Переиспользуйте клиента** - создавайте один S3 клиент и переиспользуйте его
2. **Используйте context** - всегда передавайте context для возможности отмены операций
3. **Обрабатывайте ошибки** - проверяйте все ошибки
4. **Используйте прогресс для больших файлов** - для файлов >100MB включайте прогресс-бар
5. **Валидируйте входные данные** - проверяйте параметры перед использованием
6. **Логируйте операции** - логируйте начало и завершение скачивания

## TODO

- [ ] Интеграционные тесты с MinIO
- [ ] Поддержка resume для прерванных загрузок
- [ ] Кэширование метаданных файлов
- [ ] Поддержка S3 SSE (Server-Side Encryption)
- [ ] Batch операции (скачивание нескольких файлов)
- [ ] Retry логика для транзиентных ошибок

## Лицензия

MIT
