package s3

import (
	"testing"
	"time"
)

func TestFormatBytes(t *testing.T) {
	tests := []struct {
		name     string
		bytes    int64
		expected string
	}{
		{"zero bytes", 0, "0 B"},
		{"bytes", 512, "512 B"},
		{"kilobytes", 1024, "1.0 KiB"},
		{"megabytes", 1024 * 1024, "1.0 MiB"},
		{"gigabytes", 1024 * 1024 * 1024, "1.0 GiB"},
		{"terabytes", 1024 * 1024 * 1024 * 1024, "1.0 TiB"},
		{"fractional", 1536, "1.5 KiB"},
		{"large fractional", 2560 * 1024 * 1024, "2.5 GiB"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := FormatBytes(tt.bytes)
			if result != tt.expected {
				t.Errorf("FormatBytes(%d) = %s; want %s", tt.bytes, result, tt.expected)
			}
		})
	}
}

func TestFormatDuration(t *testing.T) {
	tests := []struct {
		name     string
		duration time.Duration
		expected string
	}{
		{"milliseconds", 500 * time.Millisecond, "500ms"},
		{"seconds", 5 * time.Second, "5.0s"},
		{"minutes and seconds", 2*time.Minute + 30*time.Second, "2m30s"},
		{"hours and minutes", 1*time.Hour + 45*time.Minute, "1h45m"},
		{"just minutes", 3 * time.Minute, "3m0s"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := FormatDuration(tt.duration)
			if result != tt.expected {
				t.Errorf("FormatDuration(%v) = %s; want %s", tt.duration, result, tt.expected)
			}
		})
	}
}

func TestFormatSpeed(t *testing.T) {
	tests := []struct {
		name     string
		bps      float64
		expected string
	}{
		{"slow", 512, "512 B/s"},
		{"medium", 1024 * 500, "500.0 KiB/s"},
		{"fast", 1024 * 1024 * 10, "10.0 MiB/s"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := FormatSpeed(tt.bps)
			if result != tt.expected {
				t.Errorf("FormatSpeed(%.0f) = %s; want %s", tt.bps, result, tt.expected)
			}
		})
	}
}

func TestCalculateETA(t *testing.T) {
	tests := []struct {
		name            string
		totalBytes      int64
		downloadedBytes int64
		bytesPerSecond  float64
		expected        time.Duration
	}{
		{"half done", 1000, 500, 100, 5 * time.Second},
		{"almost done", 1000, 900, 100, 1 * time.Second},
		{"just started", 1000, 10, 10, 99 * time.Second},
		{"zero speed", 1000, 500, 0, 0},
		{"completed", 1000, 1000, 100, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := CalculateETA(tt.totalBytes, tt.downloadedBytes, tt.bytesPerSecond)
			if result != tt.expected {
				t.Errorf("CalculateETA(%d, %d, %.0f) = %v; want %v",
					tt.totalBytes, tt.downloadedBytes, tt.bytesPerSecond, result, tt.expected)
			}
		})
	}
}

func TestParseBackupFileName(t *testing.T) {
	tests := []struct {
		name      string
		fileName  string
		prefix    string
		extension string
		wantDate  string // Format: 2006-01-02
		wantError bool
	}{
		{
			name:      "valid filename",
			fileName:  "trade.20251029.gz",
			prefix:    "trade.",
			extension: ".gz",
			wantDate:  "2025-10-29",
			wantError: false,
		},
		{
			name:      "different prefix",
			fileName:  "backup.20240101.tar.gz",
			prefix:    "backup.",
			extension: ".tar.gz",
			wantDate:  "2024-01-01",
			wantError: false,
		},
		{
			name:      "invalid prefix",
			fileName:  "wrong.20251029.gz",
			prefix:    "trade.",
			extension: ".gz",
			wantError: true,
		},
		{
			name:      "invalid extension",
			fileName:  "trade.20251029.tar",
			prefix:    "trade.",
			extension: ".gz",
			wantError: true,
		},
		{
			name:      "invalid date format",
			fileName:  "trade.2025-10-29.gz",
			prefix:    "trade.",
			extension: ".gz",
			wantError: true,
		},
		{
			name:      "too short",
			fileName:  "trade.gz",
			prefix:    "trade.",
			extension: ".gz",
			wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			date, err := ParseBackupFileName(tt.fileName, tt.prefix, tt.extension)

			if tt.wantError {
				if err == nil {
					t.Errorf("ParseBackupFileName() expected error, got nil")
				}
				return
			}

			if err != nil {
				t.Errorf("ParseBackupFileName() unexpected error: %v", err)
				return
			}

			gotDate := date.Format("2006-01-02")
			if gotDate != tt.wantDate {
				t.Errorf("ParseBackupFileName() date = %s; want %s", gotDate, tt.wantDate)
			}
		})
	}
}

func TestGenerateBackupFileName(t *testing.T) {
	tests := []struct {
		name      string
		prefix    string
		date      time.Time
		extension string
		expected  string
	}{
		{
			name:      "standard format",
			prefix:    "trade.",
			date:      time.Date(2025, 10, 29, 0, 0, 0, 0, time.UTC),
			extension: ".gz",
			expected:  "trade.20251029.gz",
		},
		{
			name:      "different extension",
			prefix:    "backup.",
			date:      time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
			extension: ".tar.gz",
			expected:  "backup.20240101.tar.gz",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := GenerateBackupFileName(tt.prefix, tt.date, tt.extension)
			if result != tt.expected {
				t.Errorf("GenerateBackupFileName() = %s; want %s", result, tt.expected)
			}
		})
	}
}

func TestIsValidBackupFileName(t *testing.T) {
	tests := []struct {
		name      string
		fileName  string
		prefix    string
		extension string
		expected  bool
	}{
		{"valid", "trade.20251029.gz", "trade.", ".gz", true},
		{"invalid prefix", "wrong.20251029.gz", "trade.", ".gz", false},
		{"invalid date", "trade.2025-10-29.gz", "trade.", ".gz", false},
		{"invalid extension", "trade.20251029.tar", "trade.", ".gz", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := IsValidBackupFileName(tt.fileName, tt.prefix, tt.extension)
			if result != tt.expected {
				t.Errorf("IsValidBackupFileName() = %v; want %v", result, tt.expected)
			}
		})
	}
}
