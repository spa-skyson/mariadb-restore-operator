package mariadb

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

// Client обертка над database/sql для работы с MariaDB
type Client struct {
	db     *sql.DB
	config *Config
}

// NewClient создает новый MariaDB клиент
func NewClient(cfg *Config) (*Client, error) {
	if cfg == nil {
		return nil, fmt.Errorf("config cannot be nil")
	}

	if err := validateConfig(cfg); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}

	// Устанавливаем значения по умолчанию
	if cfg.Port == 0 {
		cfg.Port = 3306
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 30 * time.Second
	}
	if cfg.MaxOpenConns == 0 {
		cfg.MaxOpenConns = 10
	}
	if cfg.MaxIdleConns == 0 {
		cfg.MaxIdleConns = 5
	}
	if cfg.ConnMaxLifetime == 0 {
		cfg.ConnMaxLifetime = 5 * time.Minute
	}

	// Формируем DSN (Data Source Name)
	dsn := fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?timeout=%s&parseTime=true&charset=utf8mb4",
		cfg.User,
		cfg.Password,
		cfg.Host,
		cfg.Port,
		cfg.Database,
		cfg.Timeout,
	)

	// Открываем подключение
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to open database connection: %w", err)
	}

	// Настраиваем пул соединений
	db.SetMaxOpenConns(cfg.MaxOpenConns)
	db.SetMaxIdleConns(cfg.MaxIdleConns)
	db.SetConnMaxLifetime(cfg.ConnMaxLifetime)

	client := &Client{
		db:     db,
		config: cfg,
	}

	return client, nil
}

// Ping проверяет подключение к базе данных
func (c *Client) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	if err := c.db.PingContext(ctx); err != nil {
		return fmt.Errorf("failed to ping database: %w", err)
	}

	return nil
}

// Close закрывает подключение к базе данных
func (c *Client) Close() error {
	if c.db != nil {
		return c.db.Close()
	}
	return nil
}

// Exec выполняет SQL запрос без возврата результата
func (c *Client) Exec(ctx context.Context, query string, args ...interface{}) error {
	_, err := c.db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("failed to execute query: %w", err)
	}
	return nil
}

// Query выполняет SQL запрос с возвратом результата
func (c *Client) Query(ctx context.Context, query string, args ...interface{}) (*sql.Rows, error) {
	rows, err := c.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to query: %w", err)
	}
	return rows, nil
}

// QueryRow выполняет SQL запрос и возвращает одну строку
func (c *Client) QueryRow(ctx context.Context, query string, args ...interface{}) *sql.Row {
	return c.db.QueryRowContext(ctx, query, args...)
}

// DatabaseExists проверяет существование базы данных
func (c *Client) DatabaseExists(ctx context.Context, database string) (bool, error) {
	var exists bool
	query := "SELECT EXISTS(SELECT SCHEMA_NAME FROM INFORMATION_SCHEMA.SCHEMATA WHERE SCHEMA_NAME = ?)"

	err := c.QueryRow(ctx, query, database).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("failed to check database existence: %w", err)
	}

	return exists, nil
}

// CreateDatabase создает базу данных
func (c *Client) CreateDatabase(ctx context.Context, database string) error {
	query := fmt.Sprintf("CREATE DATABASE IF NOT EXISTS `%s` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci", database)
	return c.Exec(ctx, query)
}

// DropDatabase удаляет базу данных
func (c *Client) DropDatabase(ctx context.Context, database string) error {
	query := fmt.Sprintf("DROP DATABASE IF EXISTS `%s`", database)
	return c.Exec(ctx, query)
}

// ListDatabases возвращает список баз данных
func (c *Client) ListDatabases(ctx context.Context) ([]string, error) {
	query := "SHOW DATABASES"
	rows, err := c.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var databases []string
	for rows.Next() {
		var database string
		if err := rows.Scan(&database); err != nil {
			return nil, fmt.Errorf("failed to scan database name: %w", err)
		}
		databases = append(databases, database)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating databases: %w", err)
	}

	return databases, nil
}

// GetDatabaseInfo получает информацию о базе данных
func (c *Client) GetDatabaseInfo(ctx context.Context, database string) (*DatabaseInfo, error) {
	info := &DatabaseInfo{
		Name: database,
	}

	// Получаем кодировку и collation
	query := `SELECT DEFAULT_CHARACTER_SET_NAME, DEFAULT_COLLATION_NAME
              FROM INFORMATION_SCHEMA.SCHEMATA
              WHERE SCHEMA_NAME = ?`

	err := c.QueryRow(ctx, query, database).Scan(&info.CharacterSet, &info.Collation)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("database %s not found", database)
		}
		return nil, fmt.Errorf("failed to get database info: %w", err)
	}

	// Получаем размер базы данных
	sizeQuery := `SELECT COALESCE(SUM(data_length + index_length), 0)
                  FROM information_schema.TABLES
                  WHERE table_schema = ?`

	err = c.QueryRow(ctx, sizeQuery, database).Scan(&info.Size)
	if err != nil {
		return nil, fmt.Errorf("failed to get database size: %w", err)
	}

	// Получаем количество таблиц
	countQuery := `SELECT COUNT(*)
                   FROM information_schema.TABLES
                   WHERE table_schema = ?`

	err = c.QueryRow(ctx, countQuery, database).Scan(&info.TableCount)
	if err != nil {
		return nil, fmt.Errorf("failed to get table count: %w", err)
	}

	return info, nil
}

// ListTables возвращает список таблиц в базе данных
func (c *Client) ListTables(ctx context.Context, database string) ([]string, error) {
	query := "SHOW TABLES FROM `" + database + "`"
	rows, err := c.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var tables []string
	for rows.Next() {
		var table string
		if err := rows.Scan(&table); err != nil {
			return nil, fmt.Errorf("failed to scan table name: %w", err)
		}
		tables = append(tables, table)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating tables: %w", err)
	}

	return tables, nil
}

// GetTableInfo получает информацию о таблице
func (c *Client) GetTableInfo(ctx context.Context, database, table string) (*TableInfo, error) {
	info := &TableInfo{
		Name: table,
	}

	query := `SELECT ENGINE, TABLE_ROWS, DATA_LENGTH, INDEX_LENGTH,
                     DATA_LENGTH + INDEX_LENGTH AS total_size
              FROM information_schema.TABLES
              WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?`

	err := c.QueryRow(ctx, query, database, table).Scan(
		&info.Engine,
		&info.RowCount,
		&info.DataSize,
		&info.IndexSize,
		&info.TotalSize,
	)

	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("table %s.%s not found", database, table)
		}
		return nil, fmt.Errorf("failed to get table info: %w", err)
	}

	return info, nil
}

// GetServerVariable получает значение серверной переменной
func (c *Client) GetServerVariable(ctx context.Context, name string) (string, error) {
	var value string
	query := "SELECT @@GLOBAL." + name

	err := c.QueryRow(ctx, query).Scan(&value)
	if err != nil {
		return "", fmt.Errorf("failed to get server variable %s: %w", name, err)
	}

	return value, nil
}

// SetServerVariable устанавливает значение серверной переменной
func (c *Client) SetServerVariable(ctx context.Context, name, value string) error {
	query := fmt.Sprintf("SET GLOBAL %s = ?", name)
	return c.Exec(ctx, query, value)
}

// GetVersion получает версию MariaDB
func (c *Client) GetVersion(ctx context.Context) (string, error) {
	var version string
	query := "SELECT VERSION()"

	err := c.QueryRow(ctx, query).Scan(&version)
	if err != nil {
		return "", fmt.Errorf("failed to get version: %w", err)
	}

	return version, nil
}

// WaitForReady ждет готовности MariaDB сервера
func (c *Client) WaitForReady(ctx context.Context, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("timeout waiting for MariaDB to be ready")
		case <-ticker.C:
			if err := c.Ping(ctx); err == nil {
				return nil
			}
		}
	}
}

// validateConfig проверяет корректность конфигурации
func validateConfig(cfg *Config) error {
	if cfg.Host == "" {
		return fmt.Errorf("host is required")
	}

	if cfg.User == "" {
		return fmt.Errorf("user is required")
	}

	if cfg.Password == "" {
		return fmt.Errorf("password is required")
	}

	return nil
}
