package s3

import (
	"testing"
	"time"
)

func TestBackupFileSpec_FormatFileName(t *testing.T) {
	tests := []struct {
		name     string
		spec     BackupFileSpec
		expected string
	}{
		{
			name: "use today date",
			spec: BackupFileSpec{
				Prefix:       "trade.",
				UseTodayDate: true,
				Extension:    ".gz",
			},
			expected: "trade." + time.Now().Format("20060102") + ".gz",
		},
		{
			name: "use specific date",
			spec: BackupFileSpec{
				Prefix:       "trade.",
				UseTodayDate: false,
				Date:         time.Date(2025, 10, 29, 0, 0, 0, 0, time.UTC),
				Extension:    ".gz",
			},
			expected: "trade.20251029.gz",
		},
		{
			name: "default extension",
			spec: BackupFileSpec{
				Prefix:       "backup.",
				UseTodayDate: false,
				Date:         time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
				Extension:    "", // Должно использовать .gz по умолчанию
			},
			expected: "backup.20240101.gz",
		},
		{
			name: "custom extension",
			spec: BackupFileSpec{
				Prefix:       "db.",
				UseTodayDate: false,
				Date:         time.Date(2024, 12, 31, 0, 0, 0, 0, time.UTC),
				Extension:    ".tar.gz",
			},
			expected: "db.20241231.tar.gz",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.spec.FormatFileName()
			if result != tt.expected {
				t.Errorf("BackupFileSpec.FormatFileName() = %s; want %s", result, tt.expected)
			}
		})
	}
}

func TestConfig_Validation(t *testing.T) {
	tests := []struct {
		name      string
		config    Config
		wantError bool
	}{
		{
			name: "valid config",
			config: Config{
				Endpoint:        "s3.home.fwz.ru",
				Region:          "ru-1",
				AccessKeyID:     "test-key",
				SecretAccessKey: "test-secret",
				UseSSL:          true,
			},
			wantError: false,
		},
		{
			name: "missing region",
			config: Config{
				Endpoint:        "s3.home.fwz.ru",
				Region:          "",
				AccessKeyID:     "test-key",
				SecretAccessKey: "test-secret",
			},
			wantError: true,
		},
		{
			name: "missing access key",
			config: Config{
				Endpoint:        "s3.home.fwz.ru",
				Region:          "ru-1",
				AccessKeyID:     "",
				SecretAccessKey: "test-secret",
			},
			wantError: true,
		},
		{
			name: "missing secret key",
			config: Config{
				Endpoint:        "s3.home.fwz.ru",
				Region:          "ru-1",
				AccessKeyID:     "test-key",
				SecretAccessKey: "",
			},
			wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateConfig(&tt.config)
			if tt.wantError && err == nil {
				t.Errorf("validateConfig() expected error, got nil")
			}
			if !tt.wantError && err != nil {
				t.Errorf("validateConfig() unexpected error: %v", err)
			}
		})
	}
}

func TestDownloadOptions_Validation(t *testing.T) {
	tests := []struct {
		name      string
		opts      DownloadOptions
		wantError bool
	}{
		{
			name: "valid options",
			opts: DownloadOptions{
				Bucket:          "test-bucket",
				Key:             "test-key",
				DestinationPath: "/tmp/test",
				BufferSize:      1024,
			},
			wantError: false,
		},
		{
			name: "missing bucket",
			opts: DownloadOptions{
				Bucket:          "",
				Key:             "test-key",
				DestinationPath: "/tmp/test",
			},
			wantError: true,
		},
		{
			name: "missing key",
			opts: DownloadOptions{
				Bucket:          "test-bucket",
				Key:             "",
				DestinationPath: "/tmp/test",
			},
			wantError: true,
		},
		{
			name: "missing destination",
			opts: DownloadOptions{
				Bucket:          "test-bucket",
				Key:             "test-key",
				DestinationPath: "",
			},
			wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateDownloadOptions(&tt.opts)
			if tt.wantError && err == nil {
				t.Errorf("validateDownloadOptions() expected error, got nil")
			}
			if !tt.wantError && err != nil {
				t.Errorf("validateDownloadOptions() unexpected error: %v", err)
			}
		})
	}
}
