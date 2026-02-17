package mariadb

import (
	"fmt"
	"time"
)

// FormatReplicationStatus форматирует статус репликации в человекочитаемый вид
func FormatReplicationStatus(status *ReplicationStatus) string {
	if status == nil {
		return "Replication not configured"
	}

	var result string
	result += fmt.Sprintf("Master: %s:%d\n", status.MasterHost, status.MasterPort)
	result += fmt.Sprintf("IO Running: %v\n", status.SlaveIORunning)
	result += fmt.Sprintf("SQL Running: %v\n", status.SlaveSQLRunning)

	if status.SecondsBehindMaster != nil {
		result += fmt.Sprintf("Seconds Behind Master: %d\n", *status.SecondsBehindMaster)
	} else {
		result += "Seconds Behind Master: NULL\n"
	}

	if status.UsingGTID != "" {
		result += fmt.Sprintf("Using GTID: %s\n", status.UsingGTID)
		if status.GtidSlavePos != "" {
			result += fmt.Sprintf("GTID Slave Pos: %s\n", status.GtidSlavePos)
		}
	} else {
		result += fmt.Sprintf("Binlog File: %s\n", status.MasterLogFile)
		result += fmt.Sprintf("Binlog Position: %d\n", status.ReadMasterLogPos)
	}

	if status.LastIOError != "" {
		result += fmt.Sprintf("Last IO Error: %s\n", status.LastIOError)
	}

	if status.LastSQLError != "" {
		result += fmt.Sprintf("Last SQL Error: %s\n", status.LastSQLError)
	}

	return result
}

// FormatRestoreProgress форматирует прогресс восстановления
func FormatRestoreProgress(progress *RestoreProgress) string {
	if progress == nil {
		return ""
	}

	elapsed := time.Since(progress.StartTime)
	return fmt.Sprintf("%d lines processed (%.0f lines/sec) - %s - Operation: %s",
		progress.ProcessedLines,
		progress.LinesPerSecond,
		FormatDuration(elapsed),
		progress.CurrentOperation,
	)
}

// FormatDuration форматирует длительность
func FormatDuration(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}

	if d < time.Minute {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}

	if d < time.Hour {
		minutes := int(d.Minutes())
		seconds := int(d.Seconds()) % 60
		return fmt.Sprintf("%dm%ds", minutes, seconds)
	}

	hours := int(d.Hours())
	minutes := int(d.Minutes()) % 60
	return fmt.Sprintf("%dh%dm", hours, minutes)
}

// FormatBytes форматирует размер в байтах
func FormatBytes(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}

	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}

	return fmt.Sprintf("%.1f %ciB", float64(bytes)/float64(div), "KMGTPE"[exp])
}

// FormatDatabaseInfo форматирует информацию о базе данных
func FormatDatabaseInfo(info *DatabaseInfo) string {
	if info == nil {
		return ""
	}

	return fmt.Sprintf("Database: %s\nCharset: %s\nCollation: %s\nSize: %s\nTables: %d",
		info.Name,
		info.CharacterSet,
		info.Collation,
		FormatBytes(info.Size),
		info.TableCount,
	)
}

// FormatTableInfo форматирует информацию о таблице
func FormatTableInfo(info *TableInfo) string {
	if info == nil {
		return ""
	}

	return fmt.Sprintf("Table: %s\nEngine: %s\nRows: %d\nData Size: %s\nIndex Size: %s\nTotal Size: %s",
		info.Name,
		info.Engine,
		info.RowCount,
		FormatBytes(info.DataSize),
		FormatBytes(info.IndexSize),
		FormatBytes(info.TotalSize),
	)
}

// IsReplicationHealthy проверяет здоровье репликации
func IsReplicationHealthy(status *ReplicationStatus, maxLag int64) bool {
	if status == nil {
		return false
	}

	if !status.SlaveIORunning || !status.SlaveSQLRunning {
		return false
	}

	if status.LastIOError != "" || status.LastSQLError != "" {
		return false
	}

	if status.SecondsBehindMaster != nil && *status.SecondsBehindMaster > maxLag {
		return false
	}

	return true
}

// BuildDSN строит DSN (Data Source Name) для подключения
func BuildDSN(host string, port int, user, password, database string) string {
	return fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?timeout=30s&parseTime=true&charset=utf8mb4",
		user,
		password,
		host,
		port,
		database,
	)
}

// ParseMySQLError парсит ошибку MySQL и возвращает код ошибки
func ParseMySQLError(err error) (int, string) {
	if err == nil {
		return 0, ""
	}

	// Простой парсинг сообщения об ошибке
	// В реальности нужно использовать mysql.MySQLError из драйвера
	errMsg := err.Error()
	return 0, errMsg
}
