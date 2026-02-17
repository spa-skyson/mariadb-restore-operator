package s3

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/http"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// Client обертка над AWS S3 клиентом
type Client struct {
	s3Client *s3.Client
	config   *Config
}

// NewClient создает новый S3 клиент
func NewClient(ctx context.Context, cfg *Config) (*Client, error) {
	if cfg == nil {
		return nil, fmt.Errorf("config cannot be nil")
	}

	if err := validateConfig(cfg); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}

	// Создаем кастомный HTTP клиент с поддержкой insecure TLS
	httpClient := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				InsecureSkipVerify: cfg.InsecureSkipVerify,
			},
		},
	}

	// Создаем AWS config
	awsCfg, err := config.LoadDefaultConfig(ctx,
		config.WithRegion(cfg.Region),
		config.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(
			cfg.AccessKeyID,
			cfg.SecretAccessKey,
			"", // session token
		)),
		config.WithHTTPClient(httpClient),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to load AWS config: %w", err)
	}

	// Создаем S3 клиент с кастомным endpoint
	s3Client := s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		// Устанавливаем кастомный endpoint
		if cfg.Endpoint != "" {
			scheme := "https"
			if !cfg.UseSSL {
				scheme = "http"
			}
			o.BaseEndpoint = aws.String(fmt.Sprintf("%s://%s", scheme, cfg.Endpoint))
		}

		// Для S3-совместимых хранилищ (MinIO, etc) нужно использовать path-style
		o.UsePathStyle = true
	})

	return &Client{
		s3Client: s3Client,
		config:   cfg,
	}, nil
}

// HeadObject получает метаданные объекта без скачивания содержимого
func (c *Client) HeadObject(ctx context.Context, bucket, key string) (*FileInfo, error) {
	input := &s3.HeadObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	}

	result, err := c.s3Client.HeadObject(ctx, input)
	if err != nil {
		return nil, fmt.Errorf("failed to head object %s/%s: %w", bucket, key, err)
	}

	info := &FileInfo{
		Key:          key,
		Size:         aws.ToInt64(result.ContentLength),
		LastModified: aws.ToTime(result.LastModified),
		ETag:         aws.ToString(result.ETag),
		ContentType:  aws.ToString(result.ContentType),
	}

	return info, nil
}

// ObjectExists проверяет существование объекта в bucket
func (c *Client) ObjectExists(ctx context.Context, bucket, key string) (bool, error) {
	_, err := c.HeadObject(ctx, bucket, key)
	if err != nil {
		// Проверяем, является ли ошибка "NoSuchKey"
		if isNoSuchKeyError(err) {
			return false, nil
		}
		return false, fmt.Errorf("failed to check object existence: %w", err)
	}
	return true, nil
}

// ListObjects список объектов в bucket с префиксом
func (c *Client) ListObjects(ctx context.Context, bucket, prefix string, maxKeys int32) ([]FileInfo, error) {
	input := &s3.ListObjectsV2Input{
		Bucket:  aws.String(bucket),
		Prefix:  aws.String(prefix),
		MaxKeys: aws.Int32(maxKeys),
	}

	result, err := c.s3Client.ListObjectsV2(ctx, input)
	if err != nil {
		return nil, fmt.Errorf("failed to list objects in %s with prefix %s: %w", bucket, prefix, err)
	}

	var files []FileInfo
	for _, obj := range result.Contents {
		files = append(files, FileInfo{
			Key:          aws.ToString(obj.Key),
			Size:         aws.ToInt64(obj.Size),
			LastModified: aws.ToTime(obj.LastModified),
			ETag:         aws.ToString(obj.ETag),
		})
	}

	return files, nil
}

// GetBackupFile находит файл бэкапа по спецификации
func (c *Client) GetBackupFile(ctx context.Context, bucket string, spec *BackupFileSpec) (*FileInfo, error) {
	if spec == nil {
		return nil, fmt.Errorf("backup file spec cannot be nil")
	}

	// Формируем имя файла
	fileName := spec.FormatFileName()
	key := fileName

	// Проверяем существование файла
	exists, err := c.ObjectExists(ctx, bucket, key)
	if err != nil {
		return nil, fmt.Errorf("failed to check if backup file exists: %w", err)
	}

	if !exists {
		return nil, fmt.Errorf("backup file not found: %s/%s", bucket, key)
	}

	// Получаем информацию о файле
	info, err := c.HeadObject(ctx, bucket, key)
	if err != nil {
		return nil, fmt.Errorf("failed to get backup file info: %w", err)
	}

	return info, nil
}

// FindLatestBackup находит последний бэкап с указанным префиксом
func (c *Client) FindLatestBackup(ctx context.Context, bucket, prefix string) (*FileInfo, error) {
	// Получаем список файлов с префиксом
	files, err := c.ListObjects(ctx, bucket, prefix, 1000)
	if err != nil {
		return nil, fmt.Errorf("failed to list backup files: %w", err)
	}

	if len(files) == 0 {
		return nil, fmt.Errorf("no backup files found with prefix: %s", prefix)
	}

	// Находим последний файл по времени модификации
	var latest *FileInfo
	for i := range files {
		if latest == nil || files[i].LastModified.After(latest.LastModified) {
			latest = &files[i]
		}
	}

	return latest, nil
}

// validateConfig проверяет корректность конфигурации
func validateConfig(cfg *Config) error {
	if cfg.Region == "" {
		return fmt.Errorf("region is required")
	}

	if cfg.AccessKeyID == "" {
		return fmt.Errorf("access key ID is required")
	}

	if cfg.SecretAccessKey == "" {
		return fmt.Errorf("secret access key is required")
	}

	return nil
}

// isNoSuchKeyError проверяет, является ли ошибка "NoSuchKey"
func isNoSuchKeyError(err error) bool {
	if err == nil {
		return false
	}
	// Проверяем сообщение об ошибке
	// AWS SDK v2 возвращает разные типы ошибок в зависимости от S3 провайдера
	errMsg := err.Error()
	return contains(errMsg, "NoSuchKey") ||
		contains(errMsg, "NotFound") ||
		contains(errMsg, "404")
}

// contains проверяет, содержится ли подстрока в строке
func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(substr) == 0 || findSubstring(s, substr))
}

func findSubstring(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
