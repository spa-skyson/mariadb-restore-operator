package s3

import (
	"time"
)

// Config содержит конфигурацию для S3 клиента
type Config struct {
	// Endpoint - S3 endpoint URL (например: s3.amazonaws.com или s3.home.fwz.ru)
	Endpoint string

	// Region - AWS region
	Region string

	// AccessKeyID - AWS Access Key ID
	AccessKeyID string

	// SecretAccessKey - AWS Secret Access Key
	SecretAccessKey string

	// UseSSL - использовать HTTPS
	UseSSL bool

	// InsecureSkipVerify - пропустить проверку SSL сертификата
	InsecureSkipVerify bool
}

// DownloadOptions содержит параметры для скачивания файла
type DownloadOptions struct {
	// Bucket - имя S3 bucket
	Bucket string

	// Key - ключ (путь) файла в bucket
	Key string

	// DestinationPath - путь для сохранения файла
	DestinationPath string

	// BufferSize - размер буфера для скачивания (по умолчанию 10MB)
	BufferSize int64
}

// FileInfo содержит информацию о файле в S3
type FileInfo struct {
	// Key - ключ файла
	Key string

	// Size - размер файла в байтах
	Size int64

	// LastModified - время последнего изменения
	LastModified time.Time

	// ETag - ETag файла
	ETag string

	// ContentType - MIME тип содержимого
	ContentType string
}

// DownloadProgress информация о прогрессе скачивания
type DownloadProgress struct {
	// TotalBytes - общий размер файла
	TotalBytes int64

	// DownloadedBytes - количество скачанных байтов
	DownloadedBytes int64

	// Percentage - процент завершения (0-100)
	Percentage float64

	// StartTime - время начала скачивания
	StartTime time.Time

	// BytesPerSecond - скорость скачивания (байт/сек)
	BytesPerSecond float64
}

// BackupFileSpec спецификация для поиска файла бэкапа
type BackupFileSpec struct {
	// Prefix - префикс имени файла (например: "trade.")
	Prefix string

	// UseTodayDate - использовать сегодняшнюю дату
	UseTodayDate bool

	// Date - конкретная дата (если UseTodayDate = false)
	Date time.Time

	// Extension - расширение файла (по умолчанию ".gz")
	Extension string
}

// FormatFileName формирует имя файла на основе спецификации
func (s *BackupFileSpec) FormatFileName() string {
	date := s.Date
	if s.UseTodayDate {
		date = time.Now()
	}

	dateStr := date.Format("20060102") // YYYYMMDD
	ext := s.Extension
	if ext == "" {
		ext = ".gz"
	}

	return s.Prefix + dateStr + ext
}
