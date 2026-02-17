package mariadb

import (
	"bufio"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultBufferSize размер буфера по умолчанию для чтения дампа
	DefaultBufferSize = 64 * 1024 // 64 KB
)

// Restorer управляет восстановлением базы данных
type Restorer struct {
	client         *Client
	progressChan   chan RestoreProgress
	enableProgress bool
	closeOnce      sync.Once  // Гарантирует однократное закрытие канала
	mu             sync.Mutex // Защита от конкурентного доступа к каналу
}

// NewRestorer создает новый Restorer
func NewRestorer(client *Client) *Restorer {
	return &Restorer{
		client:         client,
		enableProgress: false,
	}
}

// EnableProgress включает отслеживание прогресса восстановления
func (r *Restorer) EnableProgress() chan RestoreProgress {
	r.enableProgress = true
	r.progressChan = make(chan RestoreProgress, 10)
	return r.progressChan
}

// closeProgressChannel безопасно закрывает канал прогресса
// Использует sync.Once для гарантии однократного закрытия
func (r *Restorer) closeProgressChannel() {
	if !r.enableProgress {
		return
	}

	r.closeOnce.Do(func() {
		r.mu.Lock()
		defer r.mu.Unlock()

		if r.progressChan != nil {
			close(r.progressChan)
			r.progressChan = nil
		}
	})
}

// Restore восстанавливает базу данных из дампа
func (r *Restorer) Restore(ctx context.Context, opts *RestoreOptions) error {
	if opts == nil {
		return fmt.Errorf("restore options cannot be nil")
	}

	if err := validateRestoreOptions(opts); err != nil {
		return fmt.Errorf("invalid restore options: %w", err)
	}

	startTime := time.Now()

	// Проверяем существование файла дампа
	if _, err := os.Stat(opts.DumpFilePath); os.IsNotExist(err) {
		return fmt.Errorf("dump file not found: %s", opts.DumpFilePath)
	}

	// Удаляем базу данных если требуется
	if opts.DropDatabaseIfExists {
		if err := r.client.DropDatabase(ctx, opts.Database); err != nil {
			return fmt.Errorf("failed to drop database: %w", err)
		}
	}

	// Создаем базу данных если требуется
	if opts.CreateDatabaseIfNotExists {
		if err := r.client.CreateDatabase(ctx, opts.Database); err != nil {
			return fmt.Errorf("failed to create database: %w", err)
		}
	}

	// Восстанавливаем дамп
	if err := r.restoreFromDump(ctx, opts, startTime); err != nil {
		// Закрываем канал при ошибке
		r.closeProgressChannel()
		return fmt.Errorf("failed to restore from dump: %w", err)
	}

	// Закрываем канал прогресса после успешного завершения
	// ВАЖНО: горутина в restoreCompressedDump завершится через defer перед этим моментом
	r.closeProgressChannel()

	return nil
}

// restoreFromDump восстанавливает базу данных из файла дампа
func (r *Restorer) restoreFromDump(ctx context.Context, opts *RestoreOptions, startTime time.Time) error {
	// Определяем, сжат ли файл
	isCompressed := strings.HasSuffix(opts.DumpFilePath, ".gz")

	if isCompressed {
		// Используем mysql клиент с gunzip pipe для сжатых файлов
		return r.restoreCompressedDump(ctx, opts)
	}

	// Для несжатых файлов используем прямое чтение
	return r.restoreUncompressedDump(ctx, opts, startTime)
}

// restoreCompressedDump восстанавливает сжатый дамп через mysql клиент
func (r *Restorer) restoreCompressedDump(ctx context.Context, opts *RestoreOptions) error {
	// Создаем временный файл конфигурации MySQL для безопасной передачи пароля
	// Это предотвращает утечку пароля через список процессов
	tmpFile, err := os.CreateTemp("", ".my.cnf-*")
	if err != nil {
		return fmt.Errorf("failed to create temp config file: %w", err)
	}
	defer os.Remove(tmpFile.Name())

	// Записываем конфигурацию с паролем
	configContent := fmt.Sprintf("[client]\npassword=%s\n", r.client.config.Password)
	if _, err := tmpFile.WriteString(configContent); err != nil {
		tmpFile.Close()
		return fmt.Errorf("failed to write password to temp file: %w", err)
	}

	// Устанавливаем права доступа только для владельца
	if err := tmpFile.Chmod(0600); err != nil {
		tmpFile.Close()
		return fmt.Errorf("failed to set file permissions: %w", err)
	}
	tmpFile.Close()

	// Формируем команду: gunzip < dump.sql.gz | mysql --defaults-extra-file=tmpfile -h host -u user database
	args := []string{
		fmt.Sprintf("--defaults-extra-file=%s", tmpFile.Name()),
		"-h", r.client.config.Host,
		"-P", fmt.Sprintf("%d", r.client.config.Port),
		"-u", r.client.config.User,
		// Увеличиваем таймауты для больших дампов
		"--connect-timeout=28800", // 8 часов на подключение
		"--max-allowed-packet=1G", // Максимальный размер пакета 1GB
	}

	// Формируем init-command для настройки сессии
	var initCmds []string

	// Увеличиваем серверные таймауты для длительного восстановления
	initCmds = append(initCmds, "SET SESSION wait_timeout=28800")
	initCmds = append(initCmds, "SET SESSION interactive_timeout=28800")
	initCmds = append(initCmds, "SET SESSION net_read_timeout=28800")
	initCmds = append(initCmds, "SET SESSION net_write_timeout=28800")

	// Отключаем strict mode если требуется
	if opts.DisableStrictMode {
		initCmds = append(initCmds, "SET SESSION sql_mode=''")
		initCmds = append(initCmds, "SET SESSION innodb_strict_mode=0")
	}

	if len(initCmds) > 0 {
		initCmd := strings.Join(initCmds, "; ")
		args = append(args, "--init-command", initCmd)
	}

	args = append(args, opts.Database)
	mysqlCmd := exec.CommandContext(ctx, "mysql", args...)

	// Открываем gzip файл
	file, err := os.Open(opts.DumpFilePath)
	if err != nil {
		return fmt.Errorf("failed to open dump file: %w", err)
	}
	defer file.Close()

	// Получаем размер файла для отслеживания прогресса
	fileInfo, err := file.Stat()
	if err != nil {
		return fmt.Errorf("failed to get file info: %w", err)
	}
	totalBytes := fileInfo.Size()

	// Оборачиваем file в progressReader если прогресс включен
	var fileReader io.Reader = file
	if r.enableProgress && r.progressChan != nil {
		pr := &progressReader{
			reader:       file, // Отслеживаем чтение из сжатого файла
			totalBytes:   totalBytes,
			readBytes:    0,
			progressChan: r.progressChan,
			startTime:    time.Now(),
			lastUpdate:   time.Now(),
		}

		// Запускаем горутину для периодической отправки прогресса
		done := make(chan struct{})
		finished := make(chan struct{})
		go func() {
			defer close(finished)
			ticker := time.NewTicker(1 * time.Minute) // Обновляем раз в минуту для снижения нагрузки
			defer ticker.Stop()
			for {
				select {
				case <-ticker.C:
					pr.sendProgress()
				case <-ctx.Done():
					// Контекст отменен, завершаем горутину
					return
				case <-done:
					// Горутина завершается, НЕ отправляем финальный прогресс
					// т.к. канал может быть уже закрыт в методе Restore()
					return
				}
			}
		}()
		defer func() {
			close(done)
			<-finished // Ждем полного завершения горутины перед закрытием канала
		}()

		fileReader = pr
	}

	// Создаем gzip reader из обернутого (или не обернутого) файла
	gzipReader, err := gzip.NewReader(fileReader)
	if err != nil {
		return fmt.Errorf("failed to create gzip reader: %w", err)
	}
	defer gzipReader.Close()

	// Устанавливаем stdin для mysql команды
	mysqlCmd.Stdin = gzipReader

	// Получаем stdout и stderr
	output, err := mysqlCmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("mysql restore failed: %w\nOutput: %s", err, string(output))
	}

	return nil
}

// restoreUncompressedDump восстанавливает несжатый дамп
func (r *Restorer) restoreUncompressedDump(ctx context.Context, opts *RestoreOptions, startTime time.Time) error {
	file, err := os.Open(opts.DumpFilePath)
	if err != nil {
		return fmt.Errorf("failed to open dump file: %w", err)
	}
	defer file.Close()

	bufferSize := opts.BufferSize
	if bufferSize == 0 {
		bufferSize = DefaultBufferSize
	}

	reader := bufio.NewReaderSize(file, bufferSize)
	var statement strings.Builder
	lineNumber := int64(0)

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		line, err := reader.ReadString('\n')
		if err != nil && err != io.EOF {
			return fmt.Errorf("failed to read dump file: %w", err)
		}

		lineNumber++

		// Пропускаем пустые строки и комментарии
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "--") || strings.HasPrefix(trimmed, "/*") {
			if err == io.EOF {
				break
			}
			continue
		}

		// Пропускаем глобальные операторы если требуется
		if opts.SkipGlobalStatements && strings.HasPrefix(trimmed, "SET GLOBAL") {
			if err == io.EOF {
				break
			}
			continue
		}

		// Добавляем строку к текущему оператору
		statement.WriteString(line)

		// Если оператор завершен (заканчивается на ;), выполняем его
		if strings.HasSuffix(trimmed, ";") {
			sql := statement.String()
			if err := r.client.Exec(ctx, sql); err != nil {
				return fmt.Errorf("failed to execute SQL at line %d: %w\nSQL: %s", lineNumber, err, sql)
			}

			// Отправляем прогресс
			if r.enableProgress {
				r.sendProgress(lineNumber, startTime, sql)
			}

			// Очищаем statement для следующего оператора
			statement.Reset()
		}

		if err == io.EOF {
			break
		}
	}

	// Если остался незавершенный оператор, выполняем его
	if statement.Len() > 0 {
		sql := statement.String()
		if err := r.client.Exec(ctx, sql); err != nil {
			return fmt.Errorf("failed to execute final SQL: %w\nSQL: %s", err, sql)
		}
	}

	return nil
}

// RestoreUsingMySQLClient восстанавливает дамп используя mysql клиент
// Это быстрее, чем построчное чтение, но не позволяет отслеживать прогресс
func (r *Restorer) RestoreUsingMySQLClient(ctx context.Context, opts *RestoreOptions) error {
	if opts == nil {
		return fmt.Errorf("restore options cannot be nil")
	}

	if err := validateRestoreOptions(opts); err != nil {
		return fmt.Errorf("invalid restore options: %w", err)
	}

	// Проверяем существование файла дампа
	if _, err := os.Stat(opts.DumpFilePath); os.IsNotExist(err) {
		return fmt.Errorf("dump file not found: %s", opts.DumpFilePath)
	}

	// Удаляем/создаем базу данных если требуется
	if opts.DropDatabaseIfExists {
		if err := r.client.DropDatabase(ctx, opts.Database); err != nil {
			return fmt.Errorf("failed to drop database: %w", err)
		}
	}

	if opts.CreateDatabaseIfNotExists {
		if err := r.client.CreateDatabase(ctx, opts.Database); err != nil {
			return fmt.Errorf("failed to create database: %w", err)
		}
	}

	// Создаем временный файл конфигурации MySQL для безопасной передачи пароля
	tmpFile, err := os.CreateTemp("", ".my.cnf-*")
	if err != nil {
		return fmt.Errorf("failed to create temp config file: %w", err)
	}
	defer os.Remove(tmpFile.Name())

	configContent := fmt.Sprintf("[client]\npassword=%s\n", r.client.config.Password)
	if _, err := tmpFile.WriteString(configContent); err != nil {
		tmpFile.Close()
		return fmt.Errorf("failed to write password to temp file: %w", err)
	}

	if err := tmpFile.Chmod(0600); err != nil {
		tmpFile.Close()
		return fmt.Errorf("failed to set file permissions: %w", err)
	}
	tmpFile.Close()

	// Определяем команду в зависимости от сжатия
	var cmd *exec.Cmd
	isCompressed := strings.HasSuffix(opts.DumpFilePath, ".gz")

	if isCompressed {
		// gunzip -c dump.sql.gz | mysql ...
		mysqlCmd := fmt.Sprintf("mysql --defaults-extra-file=%s -h %s -P %d -u %s --connect-timeout=28800 --max-allowed-packet=1G",
			tmpFile.Name(),
			r.client.config.Host,
			r.client.config.Port,
			r.client.config.User,
		)

		// Формируем init-command для настройки сессии
		var initCmds []string
		initCmds = append(initCmds, "SET SESSION wait_timeout=28800")
		initCmds = append(initCmds, "SET SESSION interactive_timeout=28800")
		initCmds = append(initCmds, "SET SESSION net_read_timeout=28800")
		initCmds = append(initCmds, "SET SESSION net_write_timeout=28800")

		if opts.DisableStrictMode {
			initCmds = append(initCmds, "SET SESSION sql_mode=''")
			initCmds = append(initCmds, "SET SESSION innodb_strict_mode=0")
		}

		if len(initCmds) > 0 {
			initCmd := strings.Join(initCmds, "; ")
			mysqlCmd += fmt.Sprintf(" --init-command=\"%s\"", initCmd)
		}

		mysqlCmd += fmt.Sprintf(" %s", opts.Database)

		cmd = exec.CommandContext(ctx, "sh", "-c",
			fmt.Sprintf("gunzip -c %s | %s", opts.DumpFilePath, mysqlCmd),
		)
	} else {
		// mysql ... < dump.sql
		args := []string{
			fmt.Sprintf("--defaults-extra-file=%s", tmpFile.Name()),
			"-h", r.client.config.Host,
			"-P", fmt.Sprintf("%d", r.client.config.Port),
			"-u", r.client.config.User,
			// Увеличиваем таймауты для больших дампов
			"--connect-timeout=28800",
			"--max-allowed-packet=1G",
		}

		// Формируем init-command для настройки сессии
		var initCmds []string
		initCmds = append(initCmds, "SET SESSION wait_timeout=28800")
		initCmds = append(initCmds, "SET SESSION interactive_timeout=28800")
		initCmds = append(initCmds, "SET SESSION net_read_timeout=28800")
		initCmds = append(initCmds, "SET SESSION net_write_timeout=28800")

		if opts.DisableStrictMode {
			initCmds = append(initCmds, "SET SESSION sql_mode=''")
			initCmds = append(initCmds, "SET SESSION innodb_strict_mode=0")
		}

		if len(initCmds) > 0 {
			initCmd := strings.Join(initCmds, "; ")
			args = append(args, "--init-command", initCmd)
		}

		args = append(args, opts.Database)
		cmd = exec.CommandContext(ctx, "mysql", args...)

		file, err := os.Open(opts.DumpFilePath)
		if err != nil {
			return fmt.Errorf("failed to open dump file: %w", err)
		}
		defer file.Close()

		cmd.Stdin = file
	}

	// Выполняем команду
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("mysql restore failed: %w\nOutput: %s", err, string(output))
	}

	return nil
}

// sendProgress отправляет информацию о прогрессе в канал
func (r *Restorer) sendProgress(lineNumber int64, startTime time.Time, currentSQL string) {
	elapsed := time.Since(startTime).Seconds()
	linesPerSecond := 0.0
	if elapsed > 0 {
		linesPerSecond = float64(lineNumber) / elapsed
	}

	// Определяем текущую операцию из SQL
	operation := "UNKNOWN"
	sql := strings.TrimSpace(strings.ToUpper(currentSQL))
	if strings.HasPrefix(sql, "CREATE TABLE") {
		operation = "CREATE TABLE"
	} else if strings.HasPrefix(sql, "INSERT INTO") {
		operation = "INSERT"
	} else if strings.HasPrefix(sql, "CREATE INDEX") {
		operation = "CREATE INDEX"
	} else if strings.HasPrefix(sql, "ALTER TABLE") {
		operation = "ALTER TABLE"
	}

	progress := RestoreProgress{
		ProcessedLines:   lineNumber,
		LinesPerSecond:   linesPerSecond,
		StartTime:        startTime,
		CurrentOperation: operation,
	}

	// Используем defer recover для защиты от panic при отправке в закрытый канал
	defer func() {
		if r := recover(); r != nil {
			// Канал закрыт, игнорируем ошибку
			// Это нормально при завершении восстановления
		}
	}()

	// Защищаем всю операцию отправки блокировкой
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.progressChan == nil {
		return
	}

	select {
	case r.progressChan <- progress:
	default:
		// Канал полный, пропускаем обновление
	}
}

// progressReader обертка для отслеживания прогресса чтения файла
// Используется для .gz файлов где мы не можем отслеживать SQL строки
type progressReader struct {
	reader       io.Reader
	totalBytes   int64 // размер файла
	readBytes    int64 // сколько уже прочитано
	progressChan chan RestoreProgress
	startTime    time.Time
	lastUpdate   time.Time
	mu           sync.RWMutex // защита от race condition
}

// Read реализует io.Reader с отслеживанием прогресса
func (pr *progressReader) Read(p []byte) (int, error) {
	n, err := pr.reader.Read(p)

	pr.mu.Lock()
	pr.readBytes += int64(n)
	shouldSend := time.Since(pr.lastUpdate) >= 1*time.Minute
	if shouldSend {
		pr.lastUpdate = time.Now()
	}
	pr.mu.Unlock()

	// Отправляем прогресс раз в минуту (вне блокировки)
	if shouldSend {
		pr.sendProgress()
	}

	return n, err
}

// sendProgress отправляет текущий прогресс в канал
func (pr *progressReader) sendProgress() {
	if pr.progressChan == nil {
		return
	}

	// Читаем текущие значения под блокировкой
	pr.mu.RLock()
	readBytes := pr.readBytes
	totalBytes := pr.totalBytes
	startTime := pr.startTime
	pr.mu.RUnlock()

	elapsed := time.Since(startTime).Seconds()
	bytesPerSecond := 0.0
	if elapsed > 0 {
		bytesPerSecond = float64(readBytes) / elapsed
	}

	// Рассчитываем процент (неточный для .gz файлов)
	percentage := 0.0
	if totalBytes > 0 {
		percentage = float64(readBytes) / float64(totalBytes) * 100
		// Округляем до 1 знака после запятой для читаемости
		percentage = math.Round(percentage*10) / 10
	}

	// Для .gz файлов используем байты как "строки" для совместимости
	// На самом деле это прочитанные байты из сжатого файла
	linesPerSecond := bytesPerSecond / 1024 // KB/sec

	progress := RestoreProgress{
		ProcessedLines:   readBytes / 1024, // KB прочитано
		LinesPerSecond:   linesPerSecond,   // KB/sec
		StartTime:        startTime,
		CurrentOperation: "RESTORING (compressed)", // Индикатор что это .gz файл
		Percentage:       percentage,
	}

	// Используем defer recover для защиты от panic при отправке в закрытый канал
	defer func() {
		if r := recover(); r != nil {
			// Канал закрыт, игнорируем ошибку
			// Это нормально при завершении восстановления
		}
	}()

	select {
	case pr.progressChan <- progress:
	default:
		// Канал полный, пропускаем обновление
	}
}

// validateRestoreOptions проверяет корректность опций восстановления
func validateRestoreOptions(opts *RestoreOptions) error {
	if opts.Database == "" {
		return fmt.Errorf("database is required")
	}

	if opts.DumpFilePath == "" {
		return fmt.Errorf("dump file path is required")
	}

	// Проверяем расширение файла
	ext := filepath.Ext(opts.DumpFilePath)
	if ext != ".sql" && ext != ".gz" {
		return fmt.Errorf("dump file must have .sql or .gz extension")
	}

	return nil
}
