package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// MariaDBRestoreSpec defines the desired state of MariaDBRestore
type MariaDBRestoreSpec struct {
	// MariaDB определяет целевой MariaDB кластер
	// +kubebuilder:validation:Required
	MariaDB MariaDBTarget `json:"mariadb"`

	// S3 определяет источник бэкапа в S3
	// +kubebuilder:validation:Required
	S3 S3Source `json:"s3"`

	// Replication определяет настройки репликации (опционально)
	// +optional
	Replication *ReplicationConfig `json:"replication,omitempty"`

	// StagingStorage определяет временное хранилище для больших дампов
	// +optional
	StagingStorage *StagingStorageConfig `json:"stagingStorage,omitempty"`
}

// MariaDBTarget определяет целевой MariaDB кластер
type MariaDBTarget struct {
	// Name - имя MariaDB ресурса или имя сервиса
	// +kubebuilder:validation:Required
	Name string `json:"name"`

	// Namespace - namespace где находится MariaDB
	// +kubebuilder:validation:Required
	Namespace string `json:"namespace"`

	// Database - имя базы данных для восстановления
	// +kubebuilder:validation:Required
	Database string `json:"database"`

	// RootPasswordSecret - ссылка на секрет с root паролем
	// +kubebuilder:validation:Required
	RootPasswordSecret SecretKeySelector `json:"rootPasswordSecret"`
}

// S3Source определяет источник бэкапа в S3
type S3Source struct {
	// Bucket - имя S3 bucket
	// +kubebuilder:validation:Required
	Bucket string `json:"bucket"`

	// Endpoint - S3 endpoint (например: s3.amazonaws.com или s3.home.fwz.ru)
	// +kubebuilder:validation:Required
	Endpoint string `json:"endpoint"`

	// Region - S3 region
	// +kubebuilder:validation:Required
	Region string `json:"region"`

	// UseTodayBackup - использовать бэкап за сегодняшний день
	// Если true, имя файла формируется как BackupPrefix + YYYYMMDD + .gz
	// +optional
	// +kubebuilder:default=true
	UseTodayBackup bool `json:"useTodayBackup,omitempty"`

	// BackupPrefix - префикс имени файла бэкапа (используется с UseTodayBackup=true)
	// Например: "trade." -> "trade.20251029.gz"
	// +optional
	BackupPrefix string `json:"backupPrefix,omitempty"`

	// FileName - конкретное имя файла (используется если UseTodayBackup=false)
	// +optional
	FileName string `json:"fileName,omitempty"`

	// CredentialsSecret - ссылка на секрет с S3 credentials
	// Секрет должен содержать ключи: access-key-id и secret-access-key
	// +kubebuilder:validation:Required
	CredentialsSecret SecretReference `json:"credentialsSecret"`

	// TLS - настройки TLS для S3
	// +optional
	TLS *S3TLSConfig `json:"tls,omitempty"`
}

// S3TLSConfig определяет TLS настройки для S3
type S3TLSConfig struct {
	// Enabled - включить TLS
	// +optional
	// +kubebuilder:default=true
	Enabled bool `json:"enabled,omitempty"`

	// InsecureSkipVerify - пропустить проверку сертификата (не рекомендуется)
	// +optional
	InsecureSkipVerify bool `json:"insecureSkipVerify,omitempty"`
}

// ReplicationConfig определяет настройки репликации
type ReplicationConfig struct {
	// Enabled - включить репликацию после восстановления
	// +kubebuilder:validation:Required
	Enabled bool `json:"enabled"`

	// Master - настройки внешнего мастера
	// +kubebuilder:validation:Required
	Master MasterConfig `json:"master"`

	// UseGTID - использовать GTID для репликации (рекомендуется)
	// +optional
	// +kubebuilder:default=true
	UseGTID bool `json:"useGTID,omitempty"`

	// GTIDAutoFallback - автоматически переключаться на current_pos если GTID из бэкапа
	// не найдена на мастере (binlog удалены). ВНИМАНИЕ: создаст gap в данных между
	// временем создания бэкапа и текущим моментом!
	// +optional
	// +kubebuilder:default=false
	GTIDAutoFallback bool `json:"gtidAutoFallback,omitempty"`

	// BinlogPosition - позиция в binlog (только для UseGTID=false)
	// +optional
	BinlogPosition *BinlogPosition `json:"binlogPosition,omitempty"`
}

// MasterConfig определяет настройки внешнего мастера
type MasterConfig struct {
	// Host - хост мастера
	// +kubebuilder:validation:Required
	Host string `json:"host"`

	// Port - порт мастера
	// +optional
	// +kubebuilder:default=3306
	Port int32 `json:"port,omitempty"`

	// User - пользователь для репликации
	// +kubebuilder:validation:Required
	User string `json:"user"`

	// PasswordSecret - ссылка на секрет с паролем
	// +kubebuilder:validation:Required
	PasswordSecret SecretKeySelector `json:"passwordSecret"`

	// SSL - использовать SSL для подключения к мастеру
	// +optional
	// +kubebuilder:default=false
	SSL bool `json:"ssl,omitempty"`

	// SSLSkipVerify - пропустить проверку SSL сертификата (не рекомендуется)
	// +optional
	// +kubebuilder:default=false
	SSLSkipVerify bool `json:"sslSkipVerify,omitempty"`
}

// BinlogPosition определяет позицию в binlog
type BinlogPosition struct {
	// File - имя binlog файла
	// +kubebuilder:validation:Required
	File string `json:"file"`

	// Position - позиция в binlog файле
	// +kubebuilder:validation:Required
	Position int64 `json:"position"`
}

// StagingStorageConfig определяет временное хранилище
type StagingStorageConfig struct {
	// Size - размер временного хранилища
	// +optional
	// +kubebuilder:default="15Gi"
	Size string `json:"size,omitempty"`

	// StorageClassName - имя StorageClass
	// +optional
	StorageClassName string `json:"storageClassName,omitempty"`
}

// SecretKeySelector ссылка на ключ в секрете
type SecretKeySelector struct {
	// Name - имя секрета
	// +kubebuilder:validation:Required
	Name string `json:"name"`

	// Key - ключ в секрете
	// +kubebuilder:validation:Required
	Key string `json:"key"`
}

// SecretReference ссылка на секрет
type SecretReference struct {
	// Name - имя секрета
	// +kubebuilder:validation:Required
	Name string `json:"name"`
}

// RestoreProgressStatus содержит детальную информацию о прогрессе восстановления
// +kubebuilder:validation:XValidation:rule="true",message="RestoreProgressStatus is valid"
type RestoreProgressStatus struct {
	// ProcessedLines - количество обработанных строк SQL
	// +optional
	ProcessedLines int64 `json:"processedLines,omitempty"`

	// TotalLines - общее количество строк (если известно)
	// +optional
	TotalLines int64 `json:"totalLines,omitempty"`

	// PercentComplete - процент завершения (0-100)
	// +optional
	// +kubebuilder:validation:Type=number
	PercentComplete float64 `json:"percentComplete,omitempty"`

	// CurrentOperation - текущая операция (CREATE TABLE, INSERT, etc)
	// +optional
	CurrentOperation string `json:"currentOperation,omitempty"`

	// LinesPerSecond - скорость восстановления в строках в секунду
	// +optional
	// +kubebuilder:validation:Type=number
	LinesPerSecond float64 `json:"linesPerSecond,omitempty"`

	// EstimatedTimeRemaining - примерное оставшееся время в секундах
	// +optional
	EstimatedTimeRemaining int64 `json:"estimatedTimeRemaining,omitempty"`

	// LastUpdateTime - время последнего обновления прогресса
	// +optional
	LastUpdateTime *metav1.Time `json:"lastUpdateTime,omitempty"`
}

// MariaDBRestoreStatus defines the observed state of MariaDBRestore
type MariaDBRestoreStatus struct {
	// Phase - текущая фаза процесса
	// +optional
	Phase RestorePhase `json:"phase,omitempty"`

	// Conditions - список условий
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// BackupFile - имя скачанного файла бэкапа
	// +optional
	BackupFile string `json:"backupFile,omitempty"`

	// BackupFilePath - локальный путь к скачанному файлу
	// +optional
	BackupFilePath string `json:"backupFilePath,omitempty"`

	// BackupSize - размер бэкапа
	// +optional
	BackupSize string `json:"backupSize,omitempty"`

	// RestoreStartTime - время начала восстановления
	// +optional
	RestoreStartTime *metav1.Time `json:"restoreStartTime,omitempty"`

	// RestoreCompletionTime - время завершения восстановления
	// +optional
	RestoreCompletionTime *metav1.Time `json:"restoreCompletionTime,omitempty"`

	// ReplicationStatus - статус репликации
	// +optional
	ReplicationStatus *ReplicationStatus `json:"replicationStatus,omitempty"`

	// Message - человекочитаемое сообщение
	// +optional
	Message string `json:"message,omitempty"`

	// RestoreProgress - информация о прогрессе восстановления
	// +optional
	RestoreProgress *RestoreProgressStatus `json:"restoreProgress,omitempty"`

	// CompletedAt - время успешного завершения восстановления
	// Используется для защиты от повторного восстановления
	// +optional
	CompletedAt *metav1.Time `json:"completedAt,omitempty"`

	// RestoreAttempts - количество попыток восстановления
	// Увеличивается при каждой новой попытке после сбоя
	// +optional
	RestoreAttempts int32 `json:"restoreAttempts,omitempty"`

	// BackupMetadata - метаданные из бэкапа для настройки репликации
	// Включает GTID позицию и binlog позицию
	// +optional
	BackupMetadata *BackupMetadataStatus `json:"backupMetadata,omitempty"`
}

// BackupMetadataStatus содержит метаданные из бэкапа для настройки репликации
type BackupMetadataStatus struct {
	// GTIDSlavePos - GTID позиция из бэкапа
	// +optional
	GTIDSlavePos string `json:"gtidSlavePos,omitempty"`

	// BinlogFile - имя binlog файла из бэкапа
	// +optional
	BinlogFile string `json:"binlogFile,omitempty"`

	// BinlogPosition - позиция в binlog файле из бэкапа
	// +optional
	BinlogPosition int64 `json:"binlogPosition,omitempty"`

	// HasGTID - флаг наличия GTID информации
	// +optional
	HasGTID bool `json:"hasGTID,omitempty"`

	// HasBinlog - флаг наличия binlog информации
	// +optional
	HasBinlog bool `json:"hasBinlog,omitempty"`
}

// RestorePhase фазы процесса восстановления
// +kubebuilder:validation:Enum=Pending;Downloading;Restoring;ConfiguringReplication;Ready;Failed
type RestorePhase string

const (
	RestorePhasePending                RestorePhase = "Pending"
	RestorePhaseDownloading            RestorePhase = "Downloading"
	RestorePhaseRestoring              RestorePhase = "Restoring"
	RestorePhaseConfiguringReplication RestorePhase = "ConfiguringReplication"
	RestorePhaseReady                  RestorePhase = "Ready"
	RestorePhaseFailed                 RestorePhase = "Failed"
)

// ReplicationStatus статус репликации
type ReplicationStatus struct {
	// IORunning - статус IO потока репликации
	// +optional
	IORunning bool `json:"ioRunning,omitempty"`

	// SQLRunning - статус SQL потока репликации
	// +optional
	SQLRunning bool `json:"sqlRunning,omitempty"`

	// SecondsBehindMaster - задержка репликации в секундах
	// +optional
	SecondsBehindMaster *int64 `json:"secondsBehindMaster,omitempty"`

	// LastError - последняя ошибка репликации
	// +optional
	LastError string `json:"lastError,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=mdbr
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Progress",type=number,JSONPath=`.status.restoreProgress.percentComplete`
// +kubebuilder:printcolumn:name="Attempts",type=integer,JSONPath=`.status.restoreAttempts`
// +kubebuilder:printcolumn:name="Database",type=string,JSONPath=`.spec.mariadb.database`
// +kubebuilder:printcolumn:name="Replication",type=boolean,JSONPath=`.spec.replication.enabled`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// MariaDBRestore is the Schema for the mariadbrestore API
type MariaDBRestore struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   MariaDBRestoreSpec   `json:"spec,omitempty"`
	Status MariaDBRestoreStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// MariaDBRestoreList contains a list of MariaDBRestore
type MariaDBRestoreList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []MariaDBRestore `json:"items"`
}

func init() {
	SchemeBuilder.Register(&MariaDBRestore{}, &MariaDBRestoreList{})
}
