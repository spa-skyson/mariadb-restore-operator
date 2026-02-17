package s3_test

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/spa-skyson/mariadb-restore-operator/pkg/s3"
)

// Пример создания S3 клиента
func ExampleNewClient() {
	ctx := context.Background()

	cfg := &s3.Config{
		Endpoint:           "s3.home.fwz.ru",
		Region:             "ru-1",
		AccessKeyID:        "your-access-key",
		SecretAccessKey:    "your-secret-key",
		UseSSL:             true,
		InsecureSkipVerify: false,
	}

	client, err := s3.NewClient(ctx, cfg)
	if err != nil {
		log.Fatal(err)
	}

	fmt.Printf("S3 client created for endpoint: %s\n", cfg.Endpoint)
	_ = client
}

// Пример проверки существования файла
func ExampleClient_ObjectExists() {
	ctx := context.Background()
	client := createTestClient(ctx)

	exists, err := client.ObjectExists(ctx, "my-bucket", "trade.20251029.gz")
	if err != nil {
		log.Fatal(err)
	}

	if exists {
		fmt.Println("File exists!")
	} else {
		fmt.Println("File not found")
	}
}

// Пример получения информации о файле
func ExampleClient_HeadObject() {
	ctx := context.Background()
	client := createTestClient(ctx)

	fileInfo, err := client.HeadObject(ctx, "my-bucket", "trade.20251029.gz")
	if err != nil {
		log.Fatal(err)
	}

	fmt.Printf("File: %s\n", fileInfo.Key)
	fmt.Printf("Size: %s\n", s3.FormatBytes(fileInfo.Size))
	fmt.Printf("Last modified: %s\n", fileInfo.LastModified.Format("2006-01-02 15:04:05"))
}

// Пример скачивания файла
func ExampleDownloader_Download() {
	ctx := context.Background()
	client := createTestClient(ctx)
	downloader := s3.NewDownloader(client)

	opts := &s3.DownloadOptions{
		Bucket:          "my-bucket",
		Key:             "trade.20251029.gz",
		DestinationPath: "/tmp/backup.sql.gz",
		BufferSize:      10 * 1024 * 1024, // 10 MB
	}

	err := downloader.Download(ctx, opts)
	if err != nil {
		log.Fatal(err)
	}

	fmt.Println("Download completed!")
}

// Пример скачивания с прогресс-баром
func ExampleDownloader_Download_withProgress() {
	ctx := context.Background()
	client := createTestClient(ctx)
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
}

// Пример автоматического определения файла по дате
func ExampleDownloader_DownloadBackup() {
	ctx := context.Background()
	client := createTestClient(ctx)
	downloader := s3.NewDownloader(client)

	// Скачать бэкап за сегодняшний день
	spec := &s3.BackupFileSpec{
		Prefix:       "trade.",
		UseTodayDate: true,
		Extension:    ".gz",
	}

	fileInfo, err := downloader.DownloadBackup(ctx, "my-bucket", spec, "/tmp/backup.sql.gz")
	if err != nil {
		log.Fatal(err)
	}

	fmt.Printf("Downloaded: %s (%s)\n", fileInfo.Key, s3.FormatBytes(fileInfo.Size))
}

// Пример скачивания за конкретную дату
func ExampleDownloader_DownloadBackup_specificDate() {
	ctx := context.Background()
	client := createTestClient(ctx)
	downloader := s3.NewDownloader(client)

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

	fmt.Printf("Downloaded backup from %s: %s\n",
		spec.Date.Format("2006-01-02"),
		fileInfo.Key)
}

// Пример поиска последнего бэкапа
func ExampleDownloader_DownloadLatestBackup() {
	ctx := context.Background()
	client := createTestClient(ctx)
	downloader := s3.NewDownloader(client)

	fileInfo, err := downloader.DownloadLatestBackup(
		ctx,
		"my-bucket",
		"trade.",
		"/tmp/latest-backup.sql.gz",
	)
	if err != nil {
		log.Fatal(err)
	}

	fmt.Printf("Downloaded latest backup: %s\n", fileInfo.Key)
	fmt.Printf("Last modified: %s\n", fileInfo.LastModified.Format("2006-01-02 15:04:05"))
}

// Пример списка файлов
func ExampleClient_ListObjects() {
	ctx := context.Background()
	client := createTestClient(ctx)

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
}

// Пример форматирования размера
func ExampleFormatBytes() {
	sizes := []int64{
		512,                // 512 B
		1024,               // 1 KiB
		1024 * 1024,        // 1 MiB
		1024 * 1024 * 1024, // 1 GiB
		2560 * 1024 * 1024, // 2.5 GiB
	}

	for _, size := range sizes {
		fmt.Printf("%d bytes = %s\n", size, s3.FormatBytes(size))
	}
}

// Пример парсинга имени файла
func ExampleParseBackupFileName() {
	fileName := "trade.20251029.gz"
	date, err := s3.ParseBackupFileName(fileName, "trade.", ".gz")
	if err != nil {
		log.Fatal(err)
	}

	fmt.Printf("Backup date: %s\n", date.Format("2006-01-02"))
	// Output: Backup date: 2025-10-29
}

// Пример генерации имени файла
func ExampleGenerateBackupFileName() {
	date := time.Date(2025, 10, 29, 0, 0, 0, 0, time.UTC)
	fileName := s3.GenerateBackupFileName("trade.", date, ".gz")

	fmt.Println(fileName)
	// Output: trade.20251029.gz
}

// Вспомогательная функция для создания тестового клиента
func createTestClient(ctx context.Context) *s3.Client {
	cfg := &s3.Config{
		Endpoint:        "s3.home.fwz.ru",
		Region:          "ru-1",
		AccessKeyID:     "test-key",
		SecretAccessKey: "test-secret",
		UseSSL:          true,
	}

	client, err := s3.NewClient(ctx, cfg)
	if err != nil {
		log.Fatal(err)
	}

	return client
}
