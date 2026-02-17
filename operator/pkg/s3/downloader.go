package s3

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/s3/manager"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

const (
	// DefaultBufferSize размер буфера по умолчанию (10 MB)
	DefaultBufferSize = 10 * 1024 * 1024

	// DefaultPartSize размер части для multipart download (5 MB)
	DefaultPartSize = 5 * 1024 * 1024
)

// Downloader управляет скачиванием файлов из S3
type Downloader struct {
	client         *Client
	progressChan   chan DownloadProgress
	enableProgress bool
}

// NewDownloader создает новый Downloader
func NewDownloader(client *Client) *Downloader {
	return &Downloader{
		client:         client,
		enableProgress: false,
	}
}

// EnableProgress включает отслеживание прогресса скачивания
func (d *Downloader) EnableProgress() chan DownloadProgress {
	d.enableProgress = true
	d.progressChan = make(chan DownloadProgress, 10)
	return d.progressChan
}

// Download скачивает файл из S3
func (d *Downloader) Download(ctx context.Context, opts *DownloadOptions) error {
	if opts == nil {
		return fmt.Errorf("download options cannot be nil")
	}

	if err := validateDownloadOptions(opts); err != nil {
		return fmt.Errorf("invalid download options: %w", err)
	}

	// Проверяем существование файла и получаем информацию о нем
	fileInfo, err := d.client.HeadObject(ctx, opts.Bucket, opts.Key)
	if err != nil {
		return fmt.Errorf("failed to get file info: %w", err)
	}

	// Создаем директорию если не существует
	dir := filepath.Dir(opts.DestinationPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("failed to create destination directory: %w", err)
	}

	// Создаем файл для записи
	file, err := os.Create(opts.DestinationPath)
	if err != nil {
		return fmt.Errorf("failed to create destination file: %w", err)
	}
	defer file.Close()

	// Определяем размер буфера
	bufferSize := opts.BufferSize
	if bufferSize <= 0 {
		bufferSize = DefaultBufferSize
	}

	// Скачиваем файл
	if err := d.downloadFile(ctx, opts, file, fileInfo, bufferSize); err != nil {
		// Удаляем частично скачанный файл при ошибке
		os.Remove(opts.DestinationPath)
		return fmt.Errorf("failed to download file: %w", err)
	}

	return nil
}

// downloadFile выполняет непосредственное скачивание файла
func (d *Downloader) downloadFile(ctx context.Context, opts *DownloadOptions, file *os.File, fileInfo *FileInfo, bufferSize int64) error {
	// Создаем downloader менеджер
	downloader := manager.NewDownloader(d.client.s3Client, func(d *manager.Downloader) {
		d.PartSize = DefaultPartSize
		d.Concurrency = 5
	})

	// Обертка для отслеживания прогресса
	var writer io.WriterAt = file
	if d.enableProgress {
		writer = &progressWriter{
			file:         file,
			totalBytes:   fileInfo.Size,
			progressChan: d.progressChan,
			startTime:    time.Now(),
		}
	}

	// Скачиваем объект
	input := &s3.GetObjectInput{
		Bucket: aws.String(opts.Bucket),
		Key:    aws.String(opts.Key),
	}

	_, err := downloader.Download(ctx, writer, input)
	if err != nil {
		return fmt.Errorf("download failed: %w", err)
	}

	// Закрываем канал прогресса
	if d.enableProgress && d.progressChan != nil {
		close(d.progressChan)
		d.progressChan = nil
	}

	return nil
}

// DownloadBackup скачивает бэкап по спецификации
func (d *Downloader) DownloadBackup(ctx context.Context, bucket string, spec *BackupFileSpec, destinationPath string) (*FileInfo, error) {
	// Находим файл бэкапа
	fileInfo, err := d.client.GetBackupFile(ctx, bucket, spec)
	if err != nil {
		return nil, fmt.Errorf("failed to find backup file: %w", err)
	}

	// Скачиваем файл
	opts := &DownloadOptions{
		Bucket:          bucket,
		Key:             fileInfo.Key,
		DestinationPath: destinationPath,
		BufferSize:      DefaultBufferSize,
	}

	if err := d.Download(ctx, opts); err != nil {
		return nil, fmt.Errorf("failed to download backup: %w", err)
	}

	return fileInfo, nil
}

// DownloadLatestBackup скачивает последний бэкап с указанным префиксом
func (d *Downloader) DownloadLatestBackup(ctx context.Context, bucket, prefix, destinationPath string) (*FileInfo, error) {
	// Находим последний бэкап
	fileInfo, err := d.client.FindLatestBackup(ctx, bucket, prefix)
	if err != nil {
		return nil, fmt.Errorf("failed to find latest backup: %w", err)
	}

	// Скачиваем файл
	opts := &DownloadOptions{
		Bucket:          bucket,
		Key:             fileInfo.Key,
		DestinationPath: destinationPath,
		BufferSize:      DefaultBufferSize,
	}

	if err := d.Download(ctx, opts); err != nil {
		return nil, fmt.Errorf("failed to download latest backup: %w", err)
	}

	return fileInfo, nil
}

// validateDownloadOptions проверяет корректность опций скачивания
func validateDownloadOptions(opts *DownloadOptions) error {
	if opts.Bucket == "" {
		return fmt.Errorf("bucket is required")
	}

	if opts.Key == "" {
		return fmt.Errorf("key is required")
	}

	if opts.DestinationPath == "" {
		return fmt.Errorf("destination path is required")
	}

	return nil
}

// progressWriter обертка для отслеживания прогресса записи
type progressWriter struct {
	file            *os.File
	totalBytes      int64
	downloadedBytes int64
	progressChan    chan DownloadProgress
	startTime       time.Time
	lastUpdate      time.Time
}

// WriteAt реализует io.WriterAt с отслеживанием прогресса
func (pw *progressWriter) WriteAt(p []byte, off int64) (n int, err error) {
	n, err = pw.file.WriteAt(p, off)
	if err != nil {
		return n, err
	}

	pw.downloadedBytes += int64(n)

	// Обновляем прогресс не чаще чем раз в секунду
	now := time.Now()
	if now.Sub(pw.lastUpdate) >= time.Second {
		pw.lastUpdate = now
		pw.sendProgress()
	}

	return n, nil
}

// sendProgress отправляет информацию о прогрессе в канал
func (pw *progressWriter) sendProgress() {
	if pw.progressChan == nil {
		return
	}

	elapsed := time.Since(pw.startTime).Seconds()
	bytesPerSecond := 0.0
	if elapsed > 0 {
		bytesPerSecond = float64(pw.downloadedBytes) / elapsed
	}

	percentage := 0.0
	if pw.totalBytes > 0 {
		percentage = float64(pw.downloadedBytes) / float64(pw.totalBytes) * 100
	}

	progress := DownloadProgress{
		TotalBytes:      pw.totalBytes,
		DownloadedBytes: pw.downloadedBytes,
		Percentage:      percentage,
		StartTime:       pw.startTime,
		BytesPerSecond:  bytesPerSecond,
	}

	select {
	case pw.progressChan <- progress:
	default:
		// Канал полный, пропускаем обновление
	}
}
