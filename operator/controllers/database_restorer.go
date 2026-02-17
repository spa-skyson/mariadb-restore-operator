package controllers

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	mariadbv1alpha1 "github.com/spa-skyson/mariadb-restore-operator/api/v1alpha1"
	"github.com/spa-skyson/mariadb-restore-operator/pkg/mariadb"
)

// DatabaseRestorer управляет процессом восстановления базы данных
type DatabaseRestorer struct {
	reconciler *MariaDBRestoreReconciler
}

// NewDatabaseRestorer создает новый DatabaseRestorer
func NewDatabaseRestorer(reconciler *MariaDBRestoreReconciler) *DatabaseRestorer {
	return &DatabaseRestorer{
		reconciler: reconciler,
	}
}

// Restore выполняет восстановление базы данных из дампа
func (dr *DatabaseRestorer) Restore(ctx context.Context, restore *mariadbv1alpha1.MariaDBRestore) error {
	logger := log.FromContext(ctx)

	// Получаем пароль MariaDB из секрета
	password, err := dr.reconciler.getMariaDBPassword(ctx, restore)
	if err != nil {
		return fmt.Errorf("failed to get MariaDB password: %w", err)
	}

	// Формируем хост MariaDB
	mariadbHost := fmt.Sprintf("%s.%s.svc.cluster.local",
		restore.Spec.MariaDB.Name,
		restore.Spec.MariaDB.Namespace)

	// Создаем MariaDB клиент
	mariadbConfig := &mariadb.Config{
		Host:     mariadbHost,
		Port:     3306,
		User:     "root",
		Password: password,
	}

	mariadbClient, err := mariadb.NewClient(mariadbConfig)
	if err != nil {
		return fmt.Errorf("failed to create MariaDB client: %w", err)
	}
	defer mariadbClient.Close()

	// Ждем готовности MariaDB
	logger.Info("Waiting for MariaDB to be ready", "host", mariadbHost)
	if err := mariadbClient.WaitForReady(ctx, DefaultWaitTimeout); err != nil {
		return fmt.Errorf("MariaDB is not ready: %w", err)
	}

	// Получаем путь к дампу из статуса (был сохранен в handleDownloading)
	dumpPath := restore.Status.BackupFilePath
	if dumpPath == "" {
		return fmt.Errorf("backup file path not found in status, backup might not be downloaded yet")
	}

	// Создаем restorer
	restorer := mariadb.NewRestorer(mariadbClient)

	// Включаем отслеживание прогресса
	progressChan := restorer.EnableProgress()

	// Восстанавливаем базу данных
	logger.Info("Starting database restore",
		"database", restore.Spec.MariaDB.Database,
		"dumpPath", dumpPath)

	restoreOpts := &mariadb.RestoreOptions{
		Database:                  restore.Spec.MariaDB.Database,
		DumpFilePath:              dumpPath,
		CreateDatabaseIfNotExists: true,
		DropDatabaseIfExists:      false,
		SkipGlobalStatements:      true,
		DisableStrictMode:         true, // Отключаем strict mode для совместимости со старыми дампами
	}

	// Запускаем горутину для обновления прогресса
	progressDone := make(chan struct{})
	progressCtx, progressCancel := context.WithCancel(ctx)
	defer progressCancel() // Гарантируем очистку

	go func() {
		defer close(progressDone)
		ticker := time.NewTicker(1 * time.Minute) // Обновляем статус раз в минуту
		defer ticker.Stop()

		var lastProgress mariadb.RestoreProgress
		for {
			select {
			case progress, ok := <-progressChan:
				if !ok {
					// Канал закрыт, восстановление завершено
					logger.V(1).Info("Progress channel closed, stopping progress updates")
					return
				}
				lastProgress = progress

			case <-ticker.C:
				// Обновляем статус с последним известным прогрессом
				if lastProgress.ProcessedLines > 0 {
					logger.V(1).Info("Updating restore progress",
						"lines", lastProgress.ProcessedLines,
						"operation", lastProgress.CurrentOperation)
					dr.reconciler.statusUpdater.UpdateRestoreProgress(progressCtx, restore, &lastProgress)
				}

			case <-progressCtx.Done():
				logger.V(1).Info("Progress context cancelled, stopping progress updates")
				return
			}
		}
	}()

	// Восстанавливаем базу данных с отслеживанием прогресса
	restoreErr := restorer.Restore(ctx, restoreOpts)

	// Отменяем контекст прогресса и ждем завершения горутины
	progressCancel()
	<-progressDone

	// Проверяем ошибку восстановления
	if restoreErr != nil {
		return fmt.Errorf("failed to restore database: %w", restoreErr)
	}

	// Проверяем результат
	dbInfo, err := mariadbClient.GetDatabaseInfo(ctx, restore.Spec.MariaDB.Database)
	if err != nil {
		return fmt.Errorf("failed to get database info after restore: %w", err)
	}

	logger.Info("Database restored successfully",
		"database", dbInfo.Name,
		"tables", dbInfo.TableCount,
		"size", mariadb.FormatBytes(dbInfo.Size))

	// Извлекаем метаданные из дампа для настройки репликации
	// Это нужно делать ПОСЛЕ восстановления, но ДО очистки файлов
	if restore.Spec.Replication != nil && restore.Spec.Replication.Enabled {
		logger.Info("Extracting backup metadata for replication setup", "dumpPath", dumpPath)

		metadata, err := mariadb.ExtractBackupMetadata(dumpPath, 200)
		if err != nil {
			logger.Error(err, "Failed to extract backup metadata, replication may fail")
			// Не возвращаем ошибку, т.к. восстановление прошло успешно
			// Пользователь может настроить репликацию вручную
		} else {
			logger.Info("Backup metadata extracted successfully",
				"hasGTID", metadata.HasGTID,
				"gtid", metadata.GTIDSlavePos,
				"hasBinlog", metadata.HasBinlog,
				"binlogFile", metadata.BinlogFile,
				"binlogPos", metadata.BinlogPosition)

			// Сохраняем метаданные в статус
			// ВАЖНО: Это критически важно для репликации!
			// Если не удастся сохранить, возвращаем ошибку ДО удаления дампа
			if err := dr.saveBackupMetadata(ctx, restore, metadata); err != nil {
				return fmt.Errorf("failed to save backup metadata to status (required for replication): %w", err)
			}

			logger.Info("Backup metadata saved to status successfully")
		}
	}

	// Очищаем временные файлы
	// Только после успешного сохранения метаданных (если репликация включена)
	stagingDir := filepath.Join(DefaultStagingPath, restore.Namespace, restore.Name)
	if err := os.RemoveAll(stagingDir); err != nil {
		logger.Error(err, "Failed to cleanup staging directory", "path", stagingDir)
	}

	return nil
}

// saveBackupMetadata сохраняет метаданные бэкапа в статус
// Использует retry для обработки конфликтов версий с горутиной прогресса
func (dr *DatabaseRestorer) saveBackupMetadata(ctx context.Context, restore *mariadbv1alpha1.MariaDBRestore, metadata *mariadb.BackupMetadata) error {
	logger := log.FromContext(ctx)

	// Конвертируем в формат CRD
	statusMetadata := &mariadbv1alpha1.BackupMetadataStatus{
		GTIDSlavePos:   metadata.GTIDSlavePos,
		BinlogFile:     metadata.BinlogFile,
		BinlogPosition: metadata.BinlogPosition,
		HasGTID:        metadata.HasGTID,
		HasBinlog:      metadata.HasBinlog,
	}

	// Делаем несколько попыток с получением свежей версии объекта
	// Это необходимо т.к. горутина прогресса может одновременно обновлять статус
	maxRetries := 5
	for i := 0; i < maxRetries; i++ {
		// Получаем свежую версию объекта
		current := &mariadbv1alpha1.MariaDBRestore{}
		if err := dr.reconciler.Get(ctx, client.ObjectKeyFromObject(restore), current); err != nil {
			return fmt.Errorf("failed to get current restore object: %w", err)
		}

		// Обновляем метаданные
		current.Status.BackupMetadata = statusMetadata

		// Пытаемся обновить статус
		if err := dr.reconciler.Status().Update(ctx, current); err != nil {
			// Если это конфликт версий, повторяем попытку
			if errors.IsConflict(err) {
				logger.V(1).Info("Version conflict when saving backup metadata, retrying",
					"attempt", i+1,
					"maxRetries", maxRetries)
				time.Sleep(time.Millisecond * 100 * time.Duration(i+1)) // Exponential backoff
				continue
			}
			// Другая ошибка - возвращаем её
			return fmt.Errorf("failed to update status with backup metadata: %w", err)
		}

		// Успешно обновили
		logger.V(1).Info("Backup metadata saved successfully", "attempts", i+1)
		return nil
	}

	return fmt.Errorf("failed to save backup metadata after %d retries", maxRetries)
}

// CleanupPartialRestore очищает частично восстановленную базу данных
// Вызывается когда под перезапустился и файл бэкапа потерян
func (dr *DatabaseRestorer) CleanupPartialRestore(ctx context.Context, restore *mariadbv1alpha1.MariaDBRestore) error {
	logger := log.FromContext(ctx)

	// Получаем пароль MariaDB
	password, err := dr.reconciler.getMariaDBPassword(ctx, restore)
	if err != nil {
		return fmt.Errorf("failed to get MariaDB password: %w", err)
	}

	// Формируем хост MariaDB
	mariadbHost := fmt.Sprintf("%s.%s.svc.cluster.local",
		restore.Spec.MariaDB.Name,
		restore.Spec.MariaDB.Namespace)

	// Создаем MariaDB клиент
	mariadbConfig := &mariadb.Config{
		Host:     mariadbHost,
		Port:     3306,
		User:     "root",
		Password: password,
	}

	mariadbClient, err := mariadb.NewClient(mariadbConfig)
	if err != nil {
		return fmt.Errorf("failed to create MariaDB client: %w", err)
	}
	defer mariadbClient.Close()

	// Проверяем доступность MariaDB
	if err := mariadbClient.WaitForReady(ctx, 30*time.Second); err != nil {
		return fmt.Errorf("MariaDB is not ready: %w", err)
	}

	logger.Info("Cleaning up partially restored database",
		"database", restore.Spec.MariaDB.Database,
		"host", mariadbHost)

	// Удаляем базу данных (если существует)
	if err := mariadbClient.DropDatabase(ctx, restore.Spec.MariaDB.Database); err != nil {
		// Игнорируем ошибку если БД не существует
		logger.Info("Failed to drop database (might not exist)", "error", err)
	}

	// Создаем чистую базу данных
	if err := mariadbClient.CreateDatabase(ctx, restore.Spec.MariaDB.Database); err != nil {
		return fmt.Errorf("failed to create clean database: %w", err)
	}

	logger.Info("Successfully cleaned up partial restore", "database", restore.Spec.MariaDB.Database)
	return nil
}
