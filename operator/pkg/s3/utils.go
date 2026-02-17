package s3

import (
	"fmt"
	"time"
)

// FormatBytes форматирует размер в байтах в человекочитаемый формат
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

// FormatDuration форматирует длительность в человекочитаемый формат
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

// FormatSpeed форматирует скорость в байтах/сек в человекочитаемый формат
func FormatSpeed(bytesPerSecond float64) string {
	return FormatBytes(int64(bytesPerSecond)) + "/s"
}

// CalculateETA вычисляет примерное время до завершения
func CalculateETA(totalBytes, downloadedBytes int64, bytesPerSecond float64) time.Duration {
	if bytesPerSecond <= 0 || downloadedBytes >= totalBytes {
		return 0
	}

	remainingBytes := totalBytes - downloadedBytes
	secondsRemaining := float64(remainingBytes) / bytesPerSecond

	return time.Duration(secondsRemaining * float64(time.Second))
}

// FormatProgress форматирует прогресс скачивания в строку
func FormatProgress(progress *DownloadProgress) string {
	if progress == nil {
		return ""
	}

	speed := FormatSpeed(progress.BytesPerSecond)
	eta := CalculateETA(progress.TotalBytes, progress.DownloadedBytes, progress.BytesPerSecond)

	return fmt.Sprintf("%.1f%% (%s / %s) - %s - ETA: %s",
		progress.Percentage,
		FormatBytes(progress.DownloadedBytes),
		FormatBytes(progress.TotalBytes),
		speed,
		FormatDuration(eta),
	)
}

// ParseBackupFileName парсит имя файла бэкапа и извлекает дату
// Ожидаемый формат: prefix.YYYYMMDD.extension
func ParseBackupFileName(fileName, prefix, extension string) (time.Time, error) {
	// Удаляем префикс и расширение
	if len(fileName) < len(prefix)+len(extension)+8 {
		return time.Time{}, fmt.Errorf("invalid backup file name format: %s", fileName)
	}

	// Проверяем префикс
	if fileName[:len(prefix)] != prefix {
		return time.Time{}, fmt.Errorf("file name doesn't start with expected prefix: %s", prefix)
	}

	// Проверяем расширение
	if fileName[len(fileName)-len(extension):] != extension {
		return time.Time{}, fmt.Errorf("file name doesn't end with expected extension: %s", extension)
	}

	// Извлекаем дату (YYYYMMDD)
	dateStr := fileName[len(prefix) : len(fileName)-len(extension)]
	if len(dateStr) != 8 {
		return time.Time{}, fmt.Errorf("invalid date format in file name: %s", dateStr)
	}

	// Парсим дату
	date, err := time.Parse("20060102", dateStr)
	if err != nil {
		return time.Time{}, fmt.Errorf("failed to parse date from file name: %w", err)
	}

	return date, nil
}

// GenerateBackupFileName генерирует имя файла бэкапа
func GenerateBackupFileName(prefix string, date time.Time, extension string) string {
	dateStr := date.Format("20060102")
	return prefix + dateStr + extension
}

// IsValidBackupFileName проверяет, является ли файл валидным бэкапом
func IsValidBackupFileName(fileName, prefix, extension string) bool {
	_, err := ParseBackupFileName(fileName, prefix, extension)
	return err == nil
}
