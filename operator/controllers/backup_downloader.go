package controllers

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/go-logr/logr"
	"sigs.k8s.io/controller-runtime/pkg/log"

	mariadbv1alpha1 "github.com/spa-skyson/mariadb-restore-operator/api/v1alpha1"
	"github.com/spa-skyson/mariadb-restore-operator/pkg/s3"
)

// BackupDownloader управляет скачиванием бэкапов из S3
type BackupDownloader struct {
	reconciler *MariaDBRestoreReconciler
}

// NewBackupDownloader создает новый BackupDownloader
func NewBackupDownloader(reconciler *MariaDBRestoreReconciler) *BackupDownloader {
	return &BackupDownloader{
		reconciler: reconciler,
	}
}

// Download скачивает бэкап из S3 и возвращает информацию о файле
func (bd *BackupDownloader) Download(ctx context.Context, restore *mariadbv1alpha1.MariaDBRestore) (fileName, filePath string, fileSize int64, err error) {
	logger := log.FromContext(ctx)

	// Получаем S3 credentials из секрета
	accessKey, secretKey, err := bd.reconciler.getS3Credentials(ctx, restore)
	if err != nil {
		return "", "", 0, fmt.Errorf("failed to get S3 credentials: %w", err)
	}

	// Создаем S3 клиент
	s3Config := &s3.Config{
		Endpoint:           restore.Spec.S3.Endpoint,
		Region:             restore.Spec.S3.Region,
		AccessKeyID:        accessKey,
		SecretAccessKey:    secretKey,
		UseSSL:             restore.Spec.S3.TLS != nil && restore.Spec.S3.TLS.Enabled,
		InsecureSkipVerify: restore.Spec.S3.TLS != nil && restore.Spec.S3.TLS.InsecureSkipVerify,
	}

	s3Client, err := s3.NewClient(ctx, s3Config)
	if err != nil {
		return "", "", 0, fmt.Errorf("failed to create S3 client: %w", err)
	}

	// Создаем downloader
	downloader := s3.NewDownloader(s3Client)

	// Формируем спецификацию файла
	spec := &s3.BackupFileSpec{
		Prefix:       restore.Spec.S3.BackupPrefix,
		UseTodayDate: restore.Spec.S3.UseTodayBackup,
		Extension:    ".gz",
	}

	// Если не используем сегодняшнюю дату и указан fileName
	if !restore.Spec.S3.UseTodayBackup && restore.Spec.S3.FileName != "" {
		return bd.downloadByFileName(ctx, s3Client, downloader, restore, logger)
	}

	// Скачиваем по спецификации (с автоматической датой)
	return bd.downloadBySpec(ctx, downloader, restore, spec, logger)
}

// downloadByFileName скачивает конкретный файл по имени
func (bd *BackupDownloader) downloadByFileName(
	ctx context.Context,
	s3Client *s3.Client,
	downloader *s3.Downloader,
	restore *mariadbv1alpha1.MariaDBRestore,
	logger logr.Logger,
) (string, string, int64, error) {
	// Используем прямое скачивание по имени файла
	fileInfo, err := s3Client.HeadObject(ctx, restore.Spec.S3.Bucket, restore.Spec.S3.FileName)
	if err != nil {
		return "", "", 0, fmt.Errorf("failed to get backup file info: %w", err)
	}

	// Создаем staging директорию
	stagingDir := filepath.Join(DefaultStagingPath, restore.Namespace, restore.Name)
	if err := os.MkdirAll(stagingDir, 0755); err != nil {
		return "", "", 0, fmt.Errorf("failed to create staging directory: %w", err)
	}

	destPath := filepath.Join(stagingDir, filepath.Base(restore.Spec.S3.FileName))

	opts := &s3.DownloadOptions{
		Bucket:          restore.Spec.S3.Bucket,
		Key:             restore.Spec.S3.FileName,
		DestinationPath: destPath,
	}

	if err := downloader.Download(ctx, opts); err != nil {
		return "", "", 0, fmt.Errorf("failed to download backup: %w", err)
	}

	logger.Info("Backup downloaded",
		"file", fileInfo.Key,
		"size", s3.FormatBytes(fileInfo.Size))

	return fileInfo.Key, destPath, fileInfo.Size, nil
}

// downloadBySpec скачивает файл по спецификации с автоматической датой
func (bd *BackupDownloader) downloadBySpec(
	ctx context.Context,
	downloader *s3.Downloader,
	restore *mariadbv1alpha1.MariaDBRestore,
	spec *s3.BackupFileSpec,
	logger logr.Logger,
) (string, string, int64, error) {
	stagingDir := filepath.Join(DefaultStagingPath, restore.Namespace, restore.Name)
	if err := os.MkdirAll(stagingDir, 0755); err != nil {
		return "", "", 0, fmt.Errorf("failed to create staging directory: %w", err)
	}

	destPath := filepath.Join(stagingDir, "backup.sql.gz")

	fileInfo, err := downloader.DownloadBackup(ctx, restore.Spec.S3.Bucket, spec, destPath)
	if err != nil {
		return "", "", 0, fmt.Errorf("failed to download backup: %w", err)
	}

	logger.Info("Backup downloaded",
		"file", fileInfo.Key,
		"size", s3.FormatBytes(fileInfo.Size))

	return fileInfo.Key, destPath, fileInfo.Size, nil
}
