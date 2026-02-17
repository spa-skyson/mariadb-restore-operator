package controllers

import (
	"context"
	"fmt"
	"math"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	mariadbv1alpha1 "github.com/spa-skyson/mariadb-restore-operator/api/v1alpha1"
	"github.com/spa-skyson/mariadb-restore-operator/pkg/mariadb"
)

// StatusUpdater управляет обновлением статуса MariaDBRestore ресурса
type StatusUpdater struct {
	reconciler *MariaDBRestoreReconciler
}

// NewStatusUpdater создает новый StatusUpdater
func NewStatusUpdater(reconciler *MariaDBRestoreReconciler) *StatusUpdater {
	return &StatusUpdater{
		reconciler: reconciler,
	}
}

// UpdateToFailed обновляет статус на Failed с сообщением об ошибке
func (su *StatusUpdater) UpdateToFailed(ctx context.Context, restore *mariadbv1alpha1.MariaDBRestore, message string) (ctrl.Result, error) {
	logger := log.FromContext(ctx)
	logger.Error(nil, message)

	// Защищаем обновление статуса mutex'ом
	su.reconciler.statusMutex.Lock()
	defer su.reconciler.statusMutex.Unlock()

	// Используем retry для обработки конфликтов
	err := retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		current := &mariadbv1alpha1.MariaDBRestore{}
		if err := su.reconciler.Get(ctx, client.ObjectKeyFromObject(restore), current); err != nil {
			return err
		}

		current.Status.Phase = mariadbv1alpha1.RestorePhaseFailed
		current.Status.Message = message

		return su.reconciler.Status().Update(ctx, current)
	})

	if err != nil {
		logger.Error(err, "Failed to update status to Failed")
		return ctrl.Result{}, err
	}

	return ctrl.Result{}, fmt.Errorf(message)
}

// UpdateRestoreProgress обновляет статус с информацией о прогрессе восстановления
// Использует retry для обработки конфликтов и mutex для защиты от конкурентных обновлений
func (su *StatusUpdater) UpdateRestoreProgress(ctx context.Context, restore *mariadbv1alpha1.MariaDBRestore, progress *mariadb.RestoreProgress) {
	logger := log.FromContext(ctx)

	// Защита от конкурентных обновлений
	su.reconciler.statusMutex.Lock()
	defer su.reconciler.statusMutex.Unlock()

	// Retry при конфликтах
	err := retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		// Получаем свежую версию объекта
		current := &mariadbv1alpha1.MariaDBRestore{}
		if err := su.reconciler.Get(ctx, client.ObjectKeyFromObject(restore), current); err != nil {
			return err
		}

		// Проверяем, что восстановление всё ещё в процессе
		// Если уже завершено (Ready/Failed), не обновляем прогресс
		if current.Status.Phase != mariadbv1alpha1.RestorePhaseRestoring {
			logger.V(1).Info("Restore not in Restoring phase, skipping progress update", "phase", current.Status.Phase)
			return nil
		}

		// Рассчитываем метрики прогресса
		var etaSeconds int64
		var percentComplete float64

		if progress.LinesPerSecond > 0 {
			elapsed := time.Since(progress.StartTime).Seconds()
			if elapsed > 60 {
				// Примерная оценка оставшегося времени
				etaSeconds = int64(elapsed * 0.2)
			}
		}

		// Оценка процента выполнения
		if progress.Percentage > 0 {
			percentComplete = progress.Percentage
		} else {
			// Эмпирическая оценка на основе текущей операции
			switch progress.CurrentOperation {
			case "CREATE TABLE", "CREATE DATABASE":
				percentComplete = 10.0
			case "INSERT":
				if progress.ProcessedLines > 50000 {
					percentComplete = 70.0
				} else if progress.ProcessedLines > 10000 {
					percentComplete = 50.0
				} else {
					percentComplete = 30.0
				}
			case "CREATE INDEX", "ALTER TABLE":
				percentComplete = 85.0
			default:
				percentComplete = 5.0
			}
		}

		// Округляем для читаемости
		percentComplete = math.Round(percentComplete*10) / 10

		// Обновляем прогресс
		now := metav1.Now()
		current.Status.RestoreProgress = &mariadbv1alpha1.RestoreProgressStatus{
			ProcessedLines:         progress.ProcessedLines,
			PercentComplete:        percentComplete,
			CurrentOperation:       progress.CurrentOperation,
			LinesPerSecond:         progress.LinesPerSecond,
			EstimatedTimeRemaining: etaSeconds,
			LastUpdateTime:         &now,
		}

		// Обновляем сообщение
		current.Status.Message = fmt.Sprintf("Restoring: %.1f%% complete, %d lines processed (%.0f lines/sec), operation: %s",
			percentComplete,
			progress.ProcessedLines,
			progress.LinesPerSecond,
			progress.CurrentOperation)

		if etaSeconds > 0 {
			etaMinutes := etaSeconds / 60
			current.Status.Message += fmt.Sprintf(", ETA: ~%d min", etaMinutes)
		}

		// Обновляем статус
		return su.reconciler.Status().Update(ctx, current)
	})

	// Логируем ошибки только на уровне DEBUG - конфликты ожидаемы при частых обновлениях
	if err != nil {
		logger.V(1).Info("Failed to update restore progress (this is normal)", "error", err)
	}
}

// UpdatePhase обновляет фазу процесса восстановления
func (su *StatusUpdater) UpdatePhase(ctx context.Context, restore *mariadbv1alpha1.MariaDBRestore, phase mariadbv1alpha1.RestorePhase, message string) error {
	logger := log.FromContext(ctx)

	restore.Status.Phase = phase
	restore.Status.Message = message

	if err := su.reconciler.Status().Update(ctx, restore); err != nil {
		logger.Error(err, "Failed to update phase", "phase", phase)
		return err
	}

	return nil
}

// MarkCompleted помечает восстановление как успешно завершенное
func (su *StatusUpdater) MarkCompleted(ctx context.Context, restore *mariadbv1alpha1.MariaDBRestore, replStatus *mariadbv1alpha1.ReplicationStatus) error {
	logger := log.FromContext(ctx)

	// Защищаем финальное обновление статуса mutex'ом
	su.reconciler.statusMutex.Lock()
	defer su.reconciler.statusMutex.Unlock()

	// Получаем свежую версию объекта для финального обновления
	current := &mariadbv1alpha1.MariaDBRestore{}
	if err := su.reconciler.Get(ctx, client.ObjectKeyFromObject(restore), current); err != nil {
		logger.Error(err, "Failed to get current restore for final status update")
		return err
	}

	now := metav1.Now()
	current.Status.Phase = mariadbv1alpha1.RestorePhaseReady
	current.Status.RestoreCompletionTime = &now
	current.Status.CompletedAt = &now
	current.Status.ReplicationStatus = replStatus

	if replStatus != nil {
		current.Status.Message = "Database restored and replication configured successfully"
	} else {
		current.Status.Message = "Database restored successfully"
	}

	if err := su.reconciler.Status().Update(ctx, current); err != nil {
		logger.Error(err, "Failed to update status to Ready")
		return err
	}

	logger.Info("Restore completed successfully")
	return nil
}
