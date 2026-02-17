package mariadb

import (
	"bufio"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// BackupMetadata содержит метаданные из бэкапа для настройки репликации
type BackupMetadata struct {
	// GTID позиция для репликации
	GTIDSlavePos string

	// Binlog позиция для репликации (если GTID недоступна)
	BinlogFile     string
	BinlogPosition int64

	// Флаг, показывающий что метаданные были найдены
	HasGTID   bool
	HasBinlog bool
}

var (
	// Регулярные выражения для поиска метаданных в дампе
	// Формат mysqldump/mariadb-dump:
	// -- SET GLOBAL gtid_slave_pos='0-22-4835778795,22-22-2286259254';
	gtidRegex = regexp.MustCompile(`--\s*SET\s+GLOBAL\s+gtid_slave_pos\s*=\s*'([^']+)'`)

	// -- CHANGE MASTER TO MASTER_LOG_FILE='mysql-bin.060816', MASTER_LOG_POS=885735342;
	binlogFileRegex = regexp.MustCompile(`--\s*CHANGE\s+MASTER\s+TO\s+MASTER_LOG_FILE\s*=\s*'([^']+)'`)
	binlogPosRegex  = regexp.MustCompile(`MASTER_LOG_POS\s*=\s*(\d+)`)
)

// ExtractBackupMetadata извлекает метаданные репликации из дампа
// Читает только первые N строк файла для оптимизации (обычно метаданные в начале)
func ExtractBackupMetadata(dumpPath string, maxLines int) (*BackupMetadata, error) {
	if maxLines == 0 {
		maxLines = 200 // По умолчанию читаем первые 200 строк
	}

	// Проверяем существование файла
	if _, err := os.Stat(dumpPath); os.IsNotExist(err) {
		return nil, fmt.Errorf("dump file not found: %s", dumpPath)
	}

	// Открываем файл
	file, err := os.Open(dumpPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open dump file: %w", err)
	}
	defer file.Close()

	// Определяем, сжат ли файл
	var reader io.Reader = file
	if strings.HasSuffix(dumpPath, ".gz") {
		gzReader, err := gzip.NewReader(file)
		if err != nil {
			return nil, fmt.Errorf("failed to create gzip reader: %w", err)
		}
		defer gzReader.Close()
		reader = gzReader
	}

	metadata := &BackupMetadata{}
	scanner := bufio.NewScanner(reader)
	lineCount := 0

	// Читаем файл построчно
	for scanner.Scan() {
		line := scanner.Text()
		lineCount++

		// Ограничиваем количество прочитанных строк
		if lineCount > maxLines {
			break
		}

		// Ищем GTID позицию
		if !metadata.HasGTID {
			if matches := gtidRegex.FindStringSubmatch(line); len(matches) > 1 {
				metadata.GTIDSlavePos = matches[1]
				metadata.HasGTID = true
			}
		}

		// Ищем binlog позицию
		if !metadata.HasBinlog {
			// Проверяем наличие MASTER_LOG_FILE
			if fileMatches := binlogFileRegex.FindStringSubmatch(line); len(fileMatches) > 1 {
				metadata.BinlogFile = fileMatches[1]

				// Ищем MASTER_LOG_POS в той же строке или следующих
				if posMatches := binlogPosRegex.FindStringSubmatch(line); len(posMatches) > 1 {
					pos, err := strconv.ParseInt(posMatches[1], 10, 64)
					if err == nil {
						metadata.BinlogPosition = pos
						metadata.HasBinlog = true
					}
				}
			}
		}

		// Если нашли оба параметра, можем остановиться
		if metadata.HasGTID && metadata.HasBinlog {
			break
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("error reading dump file: %w", err)
	}

	// Проверяем, что хотя бы что-то нашли
	if !metadata.HasGTID && !metadata.HasBinlog {
		return nil, fmt.Errorf("no replication metadata found in dump file (searched first %d lines)", lineCount)
	}

	return metadata, nil
}

// String возвращает строковое представление метаданных
func (m *BackupMetadata) String() string {
	var parts []string

	if m.HasGTID {
		parts = append(parts, fmt.Sprintf("GTID: %s", m.GTIDSlavePos))
	}

	if m.HasBinlog {
		parts = append(parts, fmt.Sprintf("Binlog: %s:%d", m.BinlogFile, m.BinlogPosition))
	}

	if len(parts) == 0 {
		return "No metadata"
	}

	return strings.Join(parts, ", ")
}

// Validate проверяет корректность метаданных
func (m *BackupMetadata) Validate() error {
	if !m.HasGTID && !m.HasBinlog {
		return fmt.Errorf("backup metadata is empty")
	}

	if m.HasGTID && m.GTIDSlavePos == "" {
		return fmt.Errorf("GTID is marked as present but value is empty")
	}

	if m.HasBinlog {
		if m.BinlogFile == "" {
			return fmt.Errorf("binlog file is empty")
		}
		if m.BinlogPosition == 0 {
			return fmt.Errorf("binlog position is zero")
		}
	}

	return nil
}
