package mariadb

import (
	"time"
)

// Config содержит конфигурацию для подключения к MariaDB
type Config struct {
	// Host - хост MariaDB сервера
	Host string

	// Port - порт MariaDB сервера
	Port int

	// User - имя пользователя
	User string

	// Password - пароль пользователя
	Password string

	// Database - имя базы данных (опционально)
	Database string

	// Timeout - таймаут подключения
	Timeout time.Duration

	// MaxOpenConns - максимальное количество открытых соединений
	MaxOpenConns int

	// MaxIdleConns - максимальное количество idle соединений
	MaxIdleConns int

	// ConnMaxLifetime - максимальное время жизни соединения
	ConnMaxLifetime time.Duration
}

// RestoreOptions содержит опции для восстановления базы данных
type RestoreOptions struct {
	// Database - имя базы данных для восстановления
	Database string

	// DumpFilePath - путь к файлу дампа
	DumpFilePath string

	// DropDatabaseIfExists - удалить базу данных если существует
	DropDatabaseIfExists bool

	// CreateDatabaseIfNotExists - создать базу данных если не существует
	CreateDatabaseIfNotExists bool

	// BufferSize - размер буфера для чтения дампа (по умолчанию 64KB)
	BufferSize int

	// SkipGlobalStatements - пропустить глобальные операторы (SET GLOBAL, etc)
	SkipGlobalStatements bool

	// DisableStrictMode отключает sql_mode и innodb_strict_mode при восстановлении
	// Полезно для восстановления старых дампов с ROW_FORMAT=COMPACT
	// По умолчанию: true (для максимальной совместимости)
	DisableStrictMode bool
}

// ReplicationConfig содержит конфигурацию для настройки репликации
type ReplicationConfig struct {
	// MasterHost - хост мастера
	MasterHost string

	// MasterPort - порт мастера
	MasterPort int

	// MasterUser - пользователь для репликации на мастере
	MasterUser string

	// MasterPassword - пароль для репликации
	MasterPassword string

	// UseGTID - использовать GTID для репликации
	UseGTID bool

	// GTIDMode - режим GTID (slave_pos, current_pos, или пусто)
	GTIDMode string

	// GTIDSlavePos - GTID позиция для установки перед репликацией
	// Извлекается автоматически из дампа (формат: "0-22-4835778795,22-22-2286259254")
	GTIDSlavePos string

	// GTIDAutoFallback - автоматически переключаться на current_pos при ошибке 1236
	GTIDAutoFallback bool

	// BinlogFile - имя binlog файла (только для UseGTID=false)
	BinlogFile string

	// BinlogPosition - позиция в binlog (только для UseGTID=false)
	BinlogPosition int64

	// SSL - использовать SSL для подключения к мастеру
	SSL bool

	// SSLSkipVerify - пропустить проверку SSL сертификата
	SSLSkipVerify bool
}

// ReplicationStatus содержит статус репликации
type ReplicationStatus struct {
	// SlaveIOState - состояние IO потока
	SlaveIOState string

	// SlaveIORunning - запущен ли IO поток
	SlaveIORunning bool

	// SlaveSQLRunning - запущен ли SQL поток
	SlaveSQLRunning bool

	// MasterHost - хост мастера
	MasterHost string

	// MasterPort - порт мастера
	MasterPort int

	// MasterUser - пользователь на мастере
	MasterUser string

	// MasterLogFile - текущий binlog файл мастера
	MasterLogFile string

	// ReadMasterLogPos - текущая позиция чтения в binlog мастера
	ReadMasterLogPos int64

	// RelayLogFile - текущий relay log файл
	RelayLogFile string

	// RelayLogPos - текущая позиция в relay log
	RelayLogPos int64

	// RelayMasterLogFile - binlog файл мастера для relay log
	RelayMasterLogFile string

	// ExecMasterLogPos - позиция выполнения в binlog мастера
	ExecMasterLogPos int64

	// SecondsBehindMaster - задержка репликации в секундах (nil если не определено)
	SecondsBehindMaster *int64

	// LastIOError - последняя ошибка IO потока
	LastIOError string

	// LastSQLError - последняя ошибка SQL потока
	LastSQLError string

	// UsingGTID - используется ли GTID
	UsingGTID string

	// GtidIOPos - текущая GTID позиция IO потока
	GtidIOPos string

	// GtidSlavePos - текущая GTID позиция slave
	GtidSlavePos string
}

// IsHealthy проверяет, здорова ли репликация
func (rs *ReplicationStatus) IsHealthy() bool {
	return rs.SlaveIORunning &&
		rs.SlaveSQLRunning &&
		rs.LastIOError == "" &&
		rs.LastSQLError == ""
}

// IsBehind проверяет, отстает ли репликация
func (rs *ReplicationStatus) IsBehind(threshold int64) bool {
	if rs.SecondsBehindMaster == nil {
		return false
	}
	return *rs.SecondsBehindMaster > threshold
}

// DatabaseInfo содержит информацию о базе данных
type DatabaseInfo struct {
	// Name - имя базы данных
	Name string

	// CharacterSet - кодировка базы данных
	CharacterSet string

	// Collation - collation базы данных
	Collation string

	// Size - размер базы данных в байтах
	Size int64

	// TableCount - количество таблиц
	TableCount int
}

// TableInfo содержит информацию о таблице
type TableInfo struct {
	// Name - имя таблицы
	Name string

	// Engine - storage engine (InnoDB, MyISAM, etc)
	Engine string

	// RowCount - примерное количество строк
	RowCount int64

	// DataSize - размер данных в байтах
	DataSize int64

	// IndexSize - размер индексов в байтах
	IndexSize int64

	// TotalSize - общий размер (данные + индексы)
	TotalSize int64
}

// MasterStatus содержит статус мастера
type MasterStatus struct {
	// File - текущий binlog файл
	File string

	// Position - текущая позиция в binlog
	Position int64

	// BinlogDoDB - список баз для binlog
	BinlogDoDB string

	// BinlogIgnoreDB - список игнорируемых баз
	BinlogIgnoreDB string

	// GtidCurrentPos - текущая GTID позиция
	GtidCurrentPos string
}

// ServerVariable содержит серверную переменную MariaDB
type ServerVariable struct {
	// Name - имя переменной
	Name string

	// Value - значение переменной
	Value string
}

// RestoreProgress содержит информацию о прогрессе восстановления
type RestoreProgress struct {
	// TotalLines - общее количество строк в дампе (приблизительно)
	TotalLines int64

	// ProcessedLines - количество обработанных строк
	ProcessedLines int64

	// Percentage - процент завершения (0-100)
	Percentage float64

	// StartTime - время начала восстановления
	StartTime time.Time

	// LinesPerSecond - скорость восстановления (строк/сек)
	LinesPerSecond float64

	// CurrentOperation - текущая операция (CREATE TABLE, INSERT, etc)
	CurrentOperation string
}
