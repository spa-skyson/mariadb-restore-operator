package controllers

import (
	"context"
	"fmt"

	"sigs.k8s.io/controller-runtime/pkg/log"

	mariadbv1alpha1 "github.com/spa-skyson/mariadb-restore-operator/api/v1alpha1"
	"github.com/spa-skyson/mariadb-restore-operator/pkg/mariadb"
)

// ReplicationConfigurator управляет настройкой репликации
type ReplicationConfigurator struct {
	reconciler *MariaDBRestoreReconciler
}

// NewReplicationConfigurator создает новый ReplicationConfigurator
func NewReplicationConfigurator(reconciler *MariaDBRestoreReconciler) *ReplicationConfigurator {
	return &ReplicationConfigurator{
		reconciler: reconciler,
	}
}

// Configure настраивает репликацию MariaDB
func (rc *ReplicationConfigurator) Configure(ctx context.Context, restore *mariadbv1alpha1.MariaDBRestore) (*mariadbv1alpha1.ReplicationStatus, error) {
	logger := log.FromContext(ctx)

	// Получаем пароли
	mariadbPassword, err := rc.reconciler.getMariaDBPassword(ctx, restore)
	if err != nil {
		return nil, fmt.Errorf("failed to get MariaDB password: %w", err)
	}

	replicationPassword, err := rc.reconciler.getReplicationPassword(ctx, restore)
	if err != nil {
		return nil, fmt.Errorf("failed to get replication password: %w", err)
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
		Password: mariadbPassword,
	}

	mariadbClient, err := mariadb.NewClient(mariadbConfig)
	if err != nil {
		return nil, fmt.Errorf("failed to create MariaDB client: %w", err)
	}
	defer mariadbClient.Close()

	// Создаем replication manager
	replMgr := mariadb.NewReplicationManager(mariadbClient)

	// Формируем конфигурацию репликации
	replConfig := &mariadb.ReplicationConfig{
		MasterHost:       restore.Spec.Replication.Master.Host,
		MasterPort:       int(restore.Spec.Replication.Master.Port),
		MasterUser:       restore.Spec.Replication.Master.User,
		MasterPassword:   replicationPassword,
		UseGTID:          restore.Spec.Replication.UseGTID,
		GTIDAutoFallback: restore.Spec.Replication.GTIDAutoFallback,
		SSL:              restore.Spec.Replication.Master.SSL,
		SSLSkipVerify:    restore.Spec.Replication.Master.SSLSkipVerify,
	}

	// Используем метаданные из бэкапа если доступны
	if restore.Status.BackupMetadata != nil {
		metadata := restore.Status.BackupMetadata

		// Если используется GTID и метаданные содержат GTID
		if restore.Spec.Replication.UseGTID && metadata.HasGTID && metadata.GTIDSlavePos != "" {
			logger.Info("Using GTID from backup metadata",
				"gtidSlavePos", metadata.GTIDSlavePos)
			replConfig.GTIDSlavePos = metadata.GTIDSlavePos
		}

		// Если не GTID или нет GTID в метаданных, используем binlog position
		if (!restore.Spec.Replication.UseGTID || !metadata.HasGTID) && metadata.HasBinlog {
			logger.Info("Using binlog position from backup metadata",
				"binlogFile", metadata.BinlogFile,
				"binlogPos", metadata.BinlogPosition)
			replConfig.BinlogFile = metadata.BinlogFile
			replConfig.BinlogPosition = metadata.BinlogPosition
			// Принудительно отключаем GTID если используем binlog
			replConfig.UseGTID = false
		}
	}

	// Переопределяем binlog position если явно указана в спецификации
	if restore.Spec.Replication.BinlogPosition != nil {
		logger.Info("Overriding with binlog position from spec",
			"binlogFile", restore.Spec.Replication.BinlogPosition.File,
			"binlogPos", restore.Spec.Replication.BinlogPosition.Position)
		replConfig.BinlogFile = restore.Spec.Replication.BinlogPosition.File
		replConfig.BinlogPosition = restore.Spec.Replication.BinlogPosition.Position
		replConfig.UseGTID = false
	}

	// Настраиваем репликацию
	logger.Info("Configuring replication",
		"masterHost", replConfig.MasterHost,
		"masterPort", replConfig.MasterPort,
		"useGTID", replConfig.UseGTID,
		"ssl", replConfig.SSL)

	if err := replMgr.ConfigureReplication(ctx, replConfig); err != nil {
		return nil, fmt.Errorf("failed to configure replication: %w", err)
	}

	// Получаем статус репликации
	status, err := replMgr.GetReplicationStatus(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get replication status: %w", err)
	}

	logger.Info("Replication status",
		"ioRunning", status.SlaveIORunning,
		"sqlRunning", status.SlaveSQLRunning,
		"secondsBehindMaster", status.SecondsBehindMaster)

	// Преобразуем в CRD статус
	crdStatus := &mariadbv1alpha1.ReplicationStatus{
		IORunning:           status.SlaveIORunning,
		SQLRunning:          status.SlaveSQLRunning,
		SecondsBehindMaster: status.SecondsBehindMaster,
	}

	if status.LastIOError != "" || status.LastSQLError != "" {
		crdStatus.LastError = fmt.Sprintf("IO: %s, SQL: %s", status.LastIOError, status.LastSQLError)
	}

	return crdStatus, nil
}
