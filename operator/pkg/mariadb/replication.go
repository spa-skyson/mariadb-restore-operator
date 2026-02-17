package mariadb

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// ReplicationManager управляет репликацией MariaDB
type ReplicationManager struct {
	client *Client
}

// NewReplicationManager создает новый ReplicationManager
func NewReplicationManager(client *Client) *ReplicationManager {
	return &ReplicationManager{
		client: client,
	}
}

// ConfigureReplication настраивает репликацию с внешним мастером
func (rm *ReplicationManager) ConfigureReplication(ctx context.Context, cfg *ReplicationConfig) error {
	if cfg == nil {
		return fmt.Errorf("replication config cannot be nil")
	}

	if err := validateReplicationConfig(cfg); err != nil {
		return fmt.Errorf("invalid replication config: %w", err)
	}

	// Останавливаем репликацию если она была запущена
	if err := rm.StopReplication(ctx); err != nil {
		// Игнорируем ошибку, если репликация не была настроена
		if !isNoSlaveError(err) {
			return fmt.Errorf("failed to stop replication: %w", err)
		}
	}

	// Сбрасываем настройки репликации
	if err := rm.ResetReplication(ctx); err != nil {
		if !isNoSlaveError(err) {
			return fmt.Errorf("failed to reset replication: %w", err)
		}
	}

	// Устанавливаем GTID позицию ПЕРЕД CHANGE MASTER TO (если используется GTID)
	if cfg.UseGTID && cfg.GTIDSlavePos != "" {
		if err := rm.SetGTIDSlavePos(ctx, cfg.GTIDSlavePos); err != nil {
			return fmt.Errorf("failed to set GTID slave position: %w", err)
		}
	}

	// Настраиваем CHANGE MASTER TO
	if err := rm.changeMaster(ctx, cfg); err != nil {
		return fmt.Errorf("failed to change master: %w", err)
	}

	// Запускаем репликацию
	if err := rm.StartReplication(ctx); err != nil {
		return fmt.Errorf("failed to start replication: %w", err)
	}

	// Ждем небольшую паузу для инициализации
	time.Sleep(3 * time.Second)

	// Проверяем статус репликации
	status, err := rm.GetReplicationStatus(ctx)
	if err != nil {
		return fmt.Errorf("failed to get replication status: %w", err)
	}

	// Проверяем на ошибку 1236 (GTID не найдена на мастере)
	// Если включен GTIDAutoFallback, пробуем переключиться на current_pos
	if cfg.UseGTID && cfg.GTIDAutoFallback && !status.SlaveIORunning {
		if contains(status.LastIOError, "Got fatal error 1236") ||
			contains(status.LastIOError, "Could not find GTID state") {

			// GTID из бэкапа слишком старая, binlog уже удалены на мастере
			// Переключаемся на current_pos (начнем с текущей позиции мастера)

			// Останавливаем репликацию
			_ = rm.StopReplication(ctx)

			// Сбрасываем репликацию
			_ = rm.ResetReplication(ctx)

			// Сбрасываем GTID позицию
			_ = rm.client.Exec(ctx, "RESET MASTER")

			// Настраиваем CHANGE MASTER TO с current_pos
			originalGTIDMode := cfg.GTIDMode
			cfg.GTIDMode = "current_pos"

			if err := rm.changeMaster(ctx, cfg); err != nil {
				return fmt.Errorf("failed to change master to current_pos (auto-fallback): %w", err)
			}

			// Восстанавливаем оригинальное значение
			cfg.GTIDMode = originalGTIDMode

			// Запускаем репликацию снова
			if err := rm.StartReplication(ctx); err != nil {
				return fmt.Errorf("failed to start replication with current_pos (auto-fallback): %w", err)
			}

			// Ждем и проверяем снова
			time.Sleep(2 * time.Second)
			status, err = rm.GetReplicationStatus(ctx)
			if err != nil {
				return fmt.Errorf("failed to get replication status after auto-fallback: %w", err)
			}
		}
	}

	if !status.IsHealthy() {
		return fmt.Errorf("replication is not healthy: IO=%v, SQL=%v, LastIOError=%s, LastSQLError=%s",
			status.SlaveIORunning,
			status.SlaveSQLRunning,
			status.LastIOError,
			status.LastSQLError,
		)
	}

	return nil
}

// changeMaster выполняет CHANGE MASTER TO
func (rm *ReplicationManager) changeMaster(ctx context.Context, cfg *ReplicationConfig) error {
	var query string

	if cfg.UseGTID {
		// GTID-based репликация
		gtidMode := cfg.GTIDMode
		if gtidMode == "" {
			gtidMode = "slave_pos" // По умолчанию используем slave_pos
		}

		query = fmt.Sprintf(`CHANGE MASTER TO
			MASTER_HOST='%s',
			MASTER_PORT=%d,
			MASTER_USER='%s',
			MASTER_PASSWORD='%s',
			MASTER_USE_GTID=%s`,
			cfg.MasterHost,
			cfg.MasterPort,
			cfg.MasterUser,
			cfg.MasterPassword,
			gtidMode,
		)
	} else {
		// Binlog position-based репликация
		if cfg.BinlogFile == "" || cfg.BinlogPosition == 0 {
			return fmt.Errorf("binlog file and position are required for non-GTID replication")
		}

		query = fmt.Sprintf(`CHANGE MASTER TO
			MASTER_HOST='%s',
			MASTER_PORT=%d,
			MASTER_USER='%s',
			MASTER_PASSWORD='%s',
			MASTER_LOG_FILE='%s',
			MASTER_LOG_POS=%d`,
			cfg.MasterHost,
			cfg.MasterPort,
			cfg.MasterUser,
			cfg.MasterPassword,
			cfg.BinlogFile,
			cfg.BinlogPosition,
		)
	}

	// Добавляем SSL опции
	if cfg.SSL {
		query += ", MASTER_SSL=1"
		if cfg.SSLSkipVerify {
			query += ", MASTER_SSL_VERIFY_SERVER_CERT=0"
		}
	} else {
		// Явно отключаем SSL если не требуется
		query += ", MASTER_SSL=0"
	}

	return rm.client.Exec(ctx, query)
}

// StartReplication запускает репликацию
func (rm *ReplicationManager) StartReplication(ctx context.Context) error {
	return rm.client.Exec(ctx, "START SLAVE")
}

// StopReplication останавливает репликацию
func (rm *ReplicationManager) StopReplication(ctx context.Context) error {
	return rm.client.Exec(ctx, "STOP SLAVE")
}

// ResetReplication сбрасывает настройки репликации
func (rm *ReplicationManager) ResetReplication(ctx context.Context) error {
	return rm.client.Exec(ctx, "RESET SLAVE ALL")
}

// SetGTIDSlavePos устанавливает GTID позицию для slave
// Эта позиция будет использоваться при запуске репликации с MASTER_USE_GTID=slave_pos
func (rm *ReplicationManager) SetGTIDSlavePos(ctx context.Context, gtidPos string) error {
	if gtidPos == "" {
		return fmt.Errorf("GTID position cannot be empty")
	}

	query := fmt.Sprintf("SET GLOBAL gtid_slave_pos='%s'", gtidPos)
	return rm.client.Exec(ctx, query)
}

// GetReplicationStatus получает статус репликации
func (rm *ReplicationManager) GetReplicationStatus(ctx context.Context) (*ReplicationStatus, error) {
	// Используем INFORMATION_SCHEMA.slave_status вместо SHOW SLAVE STATUS
	// для более надежного парсинга, независимо от версии MariaDB
	query := `SELECT
		Slave_IO_State,
		Master_Host,
		Master_User,
		Master_Port,
		Master_Log_File,
		Read_Master_Log_Pos,
		Relay_Log_File,
		Relay_Log_Pos,
		Relay_Master_Log_File,
		Slave_IO_Running,
		Slave_SQL_Running,
		Exec_Master_Log_Pos,
		Seconds_Behind_Master,
		Last_IO_Error,
		Last_SQL_Error,
		Using_Gtid,
		Gtid_IO_Pos,
		Gtid_Slave_Pos
	FROM INFORMATION_SCHEMA.slave_status
	WHERE Connection_name = ''`

	row := rm.client.QueryRow(ctx, query)

	status := &ReplicationStatus{}

	var (
		slaveIOState        sql.NullString
		masterHost          sql.NullString
		masterUser          sql.NullString
		masterPort          sql.NullInt64
		masterLogFile       sql.NullString
		readMasterLogPos    sql.NullInt64
		relayLogFile        sql.NullString
		relayLogPos         sql.NullInt64
		relayMasterLogFile  sql.NullString
		slaveIORunning      sql.NullString
		slaveSQLRunning     sql.NullString
		execMasterLogPos    sql.NullInt64
		secondsBehindMaster sql.NullInt64
		lastIOError         sql.NullString
		lastSQLError        sql.NullString
		usingGTID           sql.NullString
		gtidIOPos           sql.NullString
		gtidSlavePos        sql.NullString
	)

	err := row.Scan(
		&slaveIOState,
		&masterHost,
		&masterUser,
		&masterPort,
		&masterLogFile,
		&readMasterLogPos,
		&relayLogFile,
		&relayLogPos,
		&relayMasterLogFile,
		&slaveIORunning,
		&slaveSQLRunning,
		&execMasterLogPos,
		&secondsBehindMaster,
		&lastIOError,
		&lastSQLError,
		&usingGTID,
		&gtidIOPos,
		&gtidSlavePos,
	)

	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("replication not configured")
		}
		return nil, fmt.Errorf("failed to get replication status: %w", err)
	}

	// Заполняем структуру статуса
	status.SlaveIOState = slaveIOState.String
	status.SlaveIORunning = slaveIORunning.String == "Yes"
	status.SlaveSQLRunning = slaveSQLRunning.String == "Yes"
	status.MasterHost = masterHost.String
	status.MasterPort = int(masterPort.Int64)
	status.MasterUser = masterUser.String
	status.MasterLogFile = masterLogFile.String
	status.ReadMasterLogPos = readMasterLogPos.Int64
	status.RelayLogFile = relayLogFile.String
	status.RelayLogPos = relayLogPos.Int64
	status.RelayMasterLogFile = relayMasterLogFile.String
	status.ExecMasterLogPos = execMasterLogPos.Int64

	if secondsBehindMaster.Valid {
		seconds := secondsBehindMaster.Int64
		status.SecondsBehindMaster = &seconds
	}

	status.LastIOError = lastIOError.String
	status.LastSQLError = lastSQLError.String
	status.UsingGTID = usingGTID.String
	status.GtidIOPos = gtidIOPos.String
	status.GtidSlavePos = gtidSlavePos.String

	return status, nil
}

// GetMasterStatus получает статус мастера
func (rm *ReplicationManager) GetMasterStatus(ctx context.Context) (*MasterStatus, error) {
	query := "SHOW MASTER STATUS"
	row := rm.client.QueryRow(ctx, query)

	status := &MasterStatus{}

	var (
		file           string
		position       int64
		binlogDoDB     sql.NullString
		binlogIgnoreDB sql.NullString
		gtidCurrentPos sql.NullString
	)

	err := row.Scan(&file, &position, &binlogDoDB, &binlogIgnoreDB, &gtidCurrentPos)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("binary logging is not enabled")
		}
		return nil, fmt.Errorf("failed to get master status: %w", err)
	}

	status.File = file
	status.Position = position
	status.BinlogDoDB = binlogDoDB.String
	status.BinlogIgnoreDB = binlogIgnoreDB.String
	status.GtidCurrentPos = gtidCurrentPos.String

	return status, nil
}

// WaitForReplicationCatchup ждет пока репликация догонит мастер
func (rm *ReplicationManager) WaitForReplicationCatchup(ctx context.Context, maxLag int64, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("timeout waiting for replication catchup")
		case <-ticker.C:
			status, err := rm.GetReplicationStatus(ctx)
			if err != nil {
				return fmt.Errorf("failed to get replication status: %w", err)
			}

			if !status.IsHealthy() {
				return fmt.Errorf("replication is not healthy")
			}

			if status.SecondsBehindMaster != nil && *status.SecondsBehindMaster <= maxLag {
				return nil
			}
		}
	}
}

// validateReplicationConfig проверяет корректность конфигурации репликации
func validateReplicationConfig(cfg *ReplicationConfig) error {
	if cfg.MasterHost == "" {
		return fmt.Errorf("master host is required")
	}

	if cfg.MasterPort == 0 {
		cfg.MasterPort = 3306
	}

	if cfg.MasterUser == "" {
		return fmt.Errorf("master user is required")
	}

	if cfg.MasterPassword == "" {
		return fmt.Errorf("master password is required")
	}

	if !cfg.UseGTID {
		if cfg.BinlogFile == "" {
			return fmt.Errorf("binlog file is required for non-GTID replication")
		}
		if cfg.BinlogPosition == 0 {
			return fmt.Errorf("binlog position is required for non-GTID replication")
		}
	}

	return nil
}

// isNoSlaveError проверяет, является ли ошибка "no slave"
func isNoSlaveError(err error) bool {
	if err == nil {
		return false
	}
	errMsg := err.Error()
	return contains(errMsg, "Slave is not running") ||
		contains(errMsg, "This operation cannot be performed") ||
		contains(errMsg, "Slave is not configured")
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
