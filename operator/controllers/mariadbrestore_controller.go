package controllers

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	mariadbv1alpha1 "github.com/spa-skyson/mariadb-restore-operator/api/v1alpha1"
	"github.com/spa-skyson/mariadb-restore-operator/pkg/s3"
)

const (
	// DefaultStagingPath путь для временных файлов
	DefaultStagingPath = "/tmp/mariadb-restore"

	// DefaultWaitTimeout таймаут ожидания готовности MariaDB
	DefaultWaitTimeout = 5 * time.Minute

	// MaxRestoreAttempts максимальное количество попыток восстановления
	MaxRestoreAttempts = 3
)

// MariaDBRestoreReconciler reconciles a MariaDBRestore object
type MariaDBRestoreReconciler struct {
	client.Client
	Scheme *runtime.Scheme
	// statusMutex защищает от конкурентных обновлений статуса
	statusMutex sync.Mutex

	// Компоненты для разделения ответственности
	backupDownloader        *BackupDownloader
	databaseRestorer        *DatabaseRestorer
	replicationConfigurator *ReplicationConfigurator
	statusUpdater           *StatusUpdater
}

// +kubebuilder:rbac:groups=mariadb.fwz.ru,resources=mariadbrestore,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=mariadb.fwz.ru,resources=mariadbrestore/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=mariadb.fwz.ru,resources=mariadbrestore/finalizers,verbs=update
// +kubebuilder:rbac:groups=core,resources=secrets,verbs=get;list;watch
// +kubebuilder:rbac:groups=core,resources=events,verbs=create;patch

// Reconcile - основная reconcile логика
func (r *MariaDBRestoreReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	// Получаем MariaDBRestore ресурс
	restore := &mariadbv1alpha1.MariaDBRestore{}
	if err := r.Get(ctx, req.NamespacedName, restore); err != nil {
		if errors.IsNotFound(err) {
			logger.Info("MariaDBRestore resource not found. Ignoring since object must be deleted")
			return ctrl.Result{}, nil
		}
		logger.Error(err, "Failed to get MariaDBRestore")
		return ctrl.Result{}, err
	}

	// Если уже завершено успешно, ничего не делаем
	// Дополнительная защита: проверяем CompletedAt
	if restore.Status.Phase == mariadbv1alpha1.RestorePhaseReady && restore.Status.CompletedAt != nil {
		logger.Info("Restore already completed successfully",
			"backupFile", restore.Status.BackupFile,
			"completedAt", restore.Status.CompletedAt.Format(time.RFC3339))
		return ctrl.Result{}, nil
	}

	// Если произошла ошибка, не пытаемся повторять автоматически
	if restore.Status.Phase == mariadbv1alpha1.RestorePhaseFailed {
		logger.Info("Restore failed, manual intervention required")
		return ctrl.Result{}, nil
	}

	// Инициализируем статус если это первый запуск
	if restore.Status.Phase == "" {
		restore.Status.Phase = mariadbv1alpha1.RestorePhasePending
		restore.Status.RestoreStartTime = &metav1.Time{Time: time.Now()}
		if err := r.Status().Update(ctx, restore); err != nil {
			logger.Error(err, "Failed to update status to Pending")
			return ctrl.Result{}, err
		}
		return ctrl.Result{Requeue: true}, nil
	}

	// Выполняем соответствующие действия в зависимости от фазы
	switch restore.Status.Phase {
	case mariadbv1alpha1.RestorePhasePending:
		return r.handlePending(ctx, restore)
	case mariadbv1alpha1.RestorePhaseDownloading:
		return r.handleDownloading(ctx, restore)
	case mariadbv1alpha1.RestorePhaseRestoring:
		return r.handleRestoring(ctx, restore)
	case mariadbv1alpha1.RestorePhaseConfiguringReplication:
		return r.handleConfiguringReplication(ctx, restore)
	}

	return ctrl.Result{}, nil
}

// handlePending - обработка фазы Pending
func (r *MariaDBRestoreReconciler) handlePending(ctx context.Context, restore *mariadbv1alpha1.MariaDBRestore) (ctrl.Result, error) {
	logger := log.FromContext(ctx)
	logger.Info("Starting restore process")

	// Валидация конфигурации
	if err := r.validateConfig(ctx, restore); err != nil {
		return r.statusUpdater.UpdateToFailed(ctx, restore, fmt.Sprintf("Configuration validation failed: %v", err))
	}

	// Переходим к скачиванию
	restore.Status.Phase = mariadbv1alpha1.RestorePhaseDownloading
	restore.Status.Message = "Starting backup download from S3"

	if err := r.Status().Update(ctx, restore); err != nil {
		logger.Error(err, "Failed to update status to Downloading")
		return ctrl.Result{}, err
	}

	return ctrl.Result{Requeue: true}, nil
}

// handleDownloading - обработка фазы скачивания
func (r *MariaDBRestoreReconciler) handleDownloading(ctx context.Context, restore *mariadbv1alpha1.MariaDBRestore) (ctrl.Result, error) {
	logger := log.FromContext(ctx)
	logger.Info("Downloading backup from S3")

	// Используем BackupDownloader компонент
	fileName, filePath, fileSize, err := r.backupDownloader.Download(ctx, restore)
	if err != nil {
		return r.statusUpdater.UpdateToFailed(ctx, restore, fmt.Sprintf("Failed to download backup: %v", err))
	}

	restore.Status.BackupFile = fileName
	restore.Status.BackupFilePath = filePath
	restore.Status.BackupSize = s3.FormatBytes(fileSize)
	restore.Status.Phase = mariadbv1alpha1.RestorePhaseRestoring
	restore.Status.Message = fmt.Sprintf("Backup downloaded: %s (%s)", fileName, s3.FormatBytes(fileSize))

	logger.Info("Backup downloaded successfully",
		"file", fileName,
		"size", s3.FormatBytes(fileSize),
		"path", filePath)

	if err := r.Status().Update(ctx, restore); err != nil {
		logger.Error(err, "Failed to update status to Restoring")
		return ctrl.Result{}, err
	}

	return ctrl.Result{Requeue: true}, nil
}

// handleRestoring - обработка фазы восстановления
func (r *MariaDBRestoreReconciler) handleRestoring(ctx context.Context, restore *mariadbv1alpha1.MariaDBRestore) (ctrl.Result, error) {
	logger := log.FromContext(ctx)
	logger.Info("Restoring database")

	// Проверяем существование файла бэкапа
	// Если под оператора перезапустился, временные файлы могли быть потеряны
	dumpPath := restore.Status.BackupFilePath
	if dumpPath != "" {
		if _, err := os.Stat(dumpPath); os.IsNotExist(err) {
			// Увеличиваем счетчик попыток
			restore.Status.RestoreAttempts++

			logger.Info("Backup file lost (pod restart?), database might be partially restored",
				"path", dumpPath,
				"backupFile", restore.Status.BackupFile,
				"database", restore.Spec.MariaDB.Database,
				"attempt", restore.Status.RestoreAttempts,
				"maxAttempts", MaxRestoreAttempts)

			// Проверяем количество попыток
			if restore.Status.RestoreAttempts > MaxRestoreAttempts {
				return r.statusUpdater.UpdateToFailed(ctx, restore,
					fmt.Sprintf("Exceeded maximum restore attempts (%d). Manual intervention required. "+
						"Possible issues: pod restarts, insufficient resources, or corrupted backup.",
						MaxRestoreAttempts))
			}

			// Используем DatabaseRestorer для очистки
			if err := r.databaseRestorer.CleanupPartialRestore(ctx, restore); err != nil {
				logger.Error(err, "Failed to cleanup partial restore, continuing anyway")
			}

			// Возвращаемся к фазе скачивания
			restore.Status.Phase = mariadbv1alpha1.RestorePhaseDownloading
			restore.Status.Message = fmt.Sprintf("Backup file lost after pod restart (attempt %d/%d), cleaned partial restore, re-downloading",
				restore.Status.RestoreAttempts, MaxRestoreAttempts)
			restore.Status.BackupFilePath = ""

			if err := r.Status().Update(ctx, restore); err != nil {
				logger.Error(err, "Failed to update status back to Downloading")
				return ctrl.Result{}, err
			}

			return ctrl.Result{Requeue: true}, nil
		}
	}

	// Используем DatabaseRestorer компонент
	if err := r.databaseRestorer.Restore(ctx, restore); err != nil {
		return r.statusUpdater.UpdateToFailed(ctx, restore, fmt.Sprintf("Failed to restore database: %v", err))
	}

	// Защищаем финальное обновление статуса mutex'ом
	r.statusMutex.Lock()
	defer r.statusMutex.Unlock()

	// Получаем свежую версию объекта для финального обновления
	current := &mariadbv1alpha1.MariaDBRestore{}
	if err := r.Get(ctx, client.ObjectKeyFromObject(restore), current); err != nil {
		logger.Error(err, "Failed to get current restore for final status update")
		return ctrl.Result{}, err
	}

	// Если репликация включена, переходим к её настройке
	if current.Spec.Replication != nil && current.Spec.Replication.Enabled {
		current.Status.Phase = mariadbv1alpha1.RestorePhaseConfiguringReplication
		current.Status.Message = "Database restored, configuring replication"
	} else {
		now := metav1.Now()
		current.Status.Phase = mariadbv1alpha1.RestorePhaseReady
		current.Status.RestoreCompletionTime = &now
		current.Status.CompletedAt = &now
		current.Status.Message = "Database restored successfully"
	}

	logger.Info("Database restored successfully", "database", current.Spec.MariaDB.Database)

	if err := r.Status().Update(ctx, current); err != nil {
		logger.Error(err, "Failed to update status")
		return ctrl.Result{}, err
	}

	return ctrl.Result{Requeue: true}, nil
}

// handleConfiguringReplication - обработка фазы настройки репликации
func (r *MariaDBRestoreReconciler) handleConfiguringReplication(ctx context.Context, restore *mariadbv1alpha1.MariaDBRestore) (ctrl.Result, error) {
	logger := log.FromContext(ctx)
	logger.Info("Configuring replication")

	// Используем ReplicationConfigurator компонент
	replStatus, err := r.replicationConfigurator.Configure(ctx, restore)
	if err != nil {
		return r.statusUpdater.UpdateToFailed(ctx, restore, fmt.Sprintf("Failed to configure replication: %v", err))
	}

	logger.Info("Replication configured successfully",
		"ioRunning", replStatus.IORunning,
		"sqlRunning", replStatus.SQLRunning)

	// Используем StatusUpdater для финального обновления
	if err := r.statusUpdater.MarkCompleted(ctx, restore, replStatus); err != nil {
		return ctrl.Result{}, err
	}

	return ctrl.Result{}, nil
}

// validateConfig - валидация конфигурации
func (r *MariaDBRestoreReconciler) validateConfig(ctx context.Context, restore *mariadbv1alpha1.MariaDBRestore) error {
	// Проверка доступности S3 credentials
	if _, _, err := r.getS3Credentials(ctx, restore); err != nil {
		return fmt.Errorf("failed to get S3 credentials: %w", err)
	}

	// Проверка доступности MariaDB root password
	if _, err := r.getMariaDBPassword(ctx, restore); err != nil {
		return fmt.Errorf("failed to get MariaDB password: %w", err)
	}

	// Проверка параметров репликации если включена
	if restore.Spec.Replication != nil && restore.Spec.Replication.Enabled {
		if _, err := r.getReplicationPassword(ctx, restore); err != nil {
			return fmt.Errorf("failed to get replication password: %w", err)
		}
	}

	return nil
}

// getS3Credentials - получение S3 credentials из секрета
func (r *MariaDBRestoreReconciler) getS3Credentials(ctx context.Context, restore *mariadbv1alpha1.MariaDBRestore) (string, string, error) {
	secret := &corev1.Secret{}
	secretName := types.NamespacedName{
		Name:      restore.Spec.S3.CredentialsSecret.Name,
		Namespace: restore.Namespace,
	}

	if err := r.Get(ctx, secretName, secret); err != nil {
		return "", "", fmt.Errorf("failed to get S3 credentials secret: %w", err)
	}

	accessKey := string(secret.Data["access-key-id"])
	secretKey := string(secret.Data["secret-access-key"])

	if accessKey == "" || secretKey == "" {
		return "", "", fmt.Errorf("S3 credentials are empty in secret %s", secretName)
	}

	return accessKey, secretKey, nil
}

// getMariaDBPassword - получение пароля MariaDB из секрета
func (r *MariaDBRestoreReconciler) getMariaDBPassword(ctx context.Context, restore *mariadbv1alpha1.MariaDBRestore) (string, error) {
	secret := &corev1.Secret{}
	secretName := types.NamespacedName{
		Name:      restore.Spec.MariaDB.RootPasswordSecret.Name,
		Namespace: restore.Spec.MariaDB.Namespace,
	}

	if err := r.Get(ctx, secretName, secret); err != nil {
		return "", fmt.Errorf("failed to get MariaDB password secret: %w", err)
	}

	password := string(secret.Data[restore.Spec.MariaDB.RootPasswordSecret.Key])
	if password == "" {
		return "", fmt.Errorf("MariaDB password is empty in secret %s", secretName)
	}

	return password, nil
}

// getReplicationPassword - получение пароля репликации из секрета
func (r *MariaDBRestoreReconciler) getReplicationPassword(ctx context.Context, restore *mariadbv1alpha1.MariaDBRestore) (string, error) {
	if restore.Spec.Replication == nil {
		return "", fmt.Errorf("replication config is nil")
	}

	secret := &corev1.Secret{}
	secretName := types.NamespacedName{
		Name:      restore.Spec.Replication.Master.PasswordSecret.Name,
		Namespace: restore.Namespace,
	}

	if err := r.Get(ctx, secretName, secret); err != nil {
		return "", fmt.Errorf("failed to get replication password secret: %w", err)
	}

	password := string(secret.Data[restore.Spec.Replication.Master.PasswordSecret.Key])
	if password == "" {
		return "", fmt.Errorf("replication password is empty in secret %s", secretName)
	}

	return password, nil
}

// SetupWithManager sets up the controller with the Manager.
func (r *MariaDBRestoreReconciler) SetupWithManager(mgr ctrl.Manager) error {
	// Инициализируем компоненты
	r.backupDownloader = NewBackupDownloader(r)
	r.databaseRestorer = NewDatabaseRestorer(r)
	r.replicationConfigurator = NewReplicationConfigurator(r)
	r.statusUpdater = NewStatusUpdater(r)

	return ctrl.NewControllerManagedBy(mgr).
		For(&mariadbv1alpha1.MariaDBRestore{}).
		Complete(r)
}
