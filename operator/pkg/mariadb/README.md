## MariaDB Client Package

Пакет для работы с MariaDB - подключение, восстановление баз данных и управление репликацией.

## Возможности

✅ Подключение к MariaDB с пулом соединений
✅ Управление базами данных (создание, удаление, список)
✅ Восстановление из SQL дампов (.sql и .gz)
✅ Настройка репликации (GTID и binlog position)
✅ Мониторинг статуса репликации
✅ Получение информации о базах данных и таблицах
✅ Типизированные ошибки
✅ Поддержка прогресс-баров

## Установка

```go
import "github.com/spa-skyson/mariadb-restore-operator/pkg/mariadb"
```

## Использование

### Подключение к MariaDB

```go
package main

import (
    "context"
    "log"

    "github.com/spa-skyson/mariadb-restore-operator/pkg/mariadb"
)

func main() {
    ctx := context.Background()

    // Конфигурация подключения
    cfg := &mariadb.Config{
        Host:     "localhost",
        Port:     3306,
        User:     "root",
        Password: "password",
        Database: "",  // Опционально
    }

    // Создание клиента
    client, err := mariadb.NewClient(cfg)
    if err != nil {
        log.Fatal(err)
    }
    defer client.Close()

    // Проверка подключения
    if err := client.Ping(ctx); err != nil {
        log.Fatal(err)
    }

    log.Println("Connected to MariaDB!")
}
```

### Ожидание готовности сервера

```go
// Полезно при запуске в Kubernetes
err := client.WaitForReady(ctx, 60*time.Second)
if err != nil {
    log.Fatal("MariaDB not ready:", err)
}
```

### Работа с базами данных

```go
// Создать базу данных
err := client.CreateDatabase(ctx, "mydb")

// Проверить существование
exists, err := client.DatabaseExists(ctx, "mydb")

// Удалить базу данных
err = client.DropDatabase(ctx, "mydb")

// Список баз данных
databases, err := client.ListDatabases(ctx)
for _, db := range databases {
    fmt.Println(db)
}

// Информация о базе данных
info, err := client.GetDatabaseInfo(ctx, "mydb")
fmt.Printf("Database: %s\n", info.Name)
fmt.Printf("Size: %s\n", mariadb.FormatBytes(info.Size))
fmt.Printf("Tables: %d\n", info.TableCount)
```

### Восстановление из дампа

#### Простое восстановление

```go
restorer := mariadb.NewRestorer(client)

opts := &mariadb.RestoreOptions{
    Database:                   "trade",
    DumpFilePath:               "/tmp/backup.sql.gz",
    CreateDatabaseIfNotExists:  true,
    DropDatabaseIfExists:       false,
}

err := restorer.Restore(ctx, opts)
if err != nil {
    log.Fatal(err)
}
```

#### Восстановление с прогресс-баром

```go
restorer := mariadb.NewRestorer(client)

// Включаем отслеживание прогресса
progressChan := restorer.EnableProgress()

// Запускаем восстановление в горутине
go func() {
    opts := &mariadb.RestoreOptions{
        Database:                  "trade",
        DumpFilePath:              "/tmp/backup.sql.gz",
        CreateDatabaseIfNotExists: true,
    }

    err := restorer.Restore(ctx, opts)
    if err != nil {
        log.Fatal(err)
    }
}()

// Отображаем прогресс
for progress := range progressChan {
    fmt.Printf("\r%s", mariadb.FormatRestoreProgress(&progress))
}
fmt.Println("\nRestore completed!")
```

#### Быстрое восстановление через mysql клиент

```go
// Быстрее, но без прогресс-бара
err := restorer.RestoreUsingMySQLClient(ctx, opts)
```

### Настройка репликации

#### GTID-based репликация (рекомендуется)

```go
replMgr := mariadb.NewReplicationManager(client)

cfg := &mariadb.ReplicationConfig{
    MasterHost:     "master.example.com",
    MasterPort:     3306,
    MasterUser:     "replication_user",
    MasterPassword: "replication_password",
    UseGTID:        true,
    GTIDMode:       "slave_pos",  // или "current_pos"
}

err := replMgr.ConfigureReplication(ctx, cfg)
if err != nil {
    log.Fatal(err)
}

fmt.Println("Replication configured!")
```

#### Binlog position-based репликация

```go
cfg := &mariadb.ReplicationConfig{
    MasterHost:     "master.example.com",
    MasterPort:     3306,
    MasterUser:     "replication_user",
    MasterPassword: "replication_password",
    UseGTID:        false,
    BinlogFile:     "mysql-bin.000123",
    BinlogPosition: 45678,
}

err := replMgr.ConfigureReplication(ctx, cfg)
```

### Управление репликацией

```go
replMgr := mariadb.NewReplicationManager(client)

// Запустить репликацию
err := replMgr.StartReplication(ctx)

// Остановить репликацию
err = replMgr.StopReplication(ctx)

// Сбросить настройки репликации
err = replMgr.ResetReplication(ctx)
```

### Проверка статуса репликации

```go
status, err := replMgr.GetReplicationStatus(ctx)
if err != nil {
    log.Fatal(err)
}

fmt.Println(mariadb.FormatReplicationStatus(status))

// Или проверить конкретные параметры
if status.IsHealthy() {
    fmt.Println("Replication is healthy!")
} else {
    fmt.Printf("Replication issues:\n")
    fmt.Printf("  IO Running: %v\n", status.SlaveIORunning)
    fmt.Printf("  SQL Running: %v\n", status.SlaveSQLRunning)
    fmt.Printf("  Last IO Error: %s\n", status.LastIOError)
    fmt.Printf("  Last SQL Error: %s\n", status.LastSQLError)
}

// Проверить задержку
if status.IsBehind(10) {
    fmt.Printf("Replication is behind by %d seconds\n", *status.SecondsBehindMaster)
}
```

### Ожидание синхронизации репликации

```go
// Подождать пока репликация догонит (макс задержка 5 сек, таймаут 5 минут)
err := replMgr.WaitForReplicationCatchup(ctx, 5, 5*time.Minute)
if err != nil {
    log.Fatal("Replication did not catch up:", err)
}

fmt.Println("Replication is in sync!")
```

### Получение статуса мастера

```go
masterStatus, err := replMgr.GetMasterStatus(ctx)
if err != nil {
    log.Fatal(err)
}

fmt.Printf("Binlog File: %s\n", masterStatus.File)
fmt.Printf("Position: %d\n", masterStatus.Position)
fmt.Printf("GTID: %s\n", masterStatus.GtidCurrentPos)
```

### Работа с таблицами

```go
// Список таблиц
tables, err := client.ListTables(ctx, "mydb")
for _, table := range tables {
    fmt.Println(table)
}

// Информация о таблице
tableInfo, err := client.GetTableInfo(ctx, "mydb", "users")
fmt.Println(mariadb.FormatTableInfo(tableInfo))
```

### Получение версии MariaDB

```go
version, err := client.GetVersion(ctx)
fmt.Printf("MariaDB version: %s\n", version)
```

### Серверные переменные

```go
// Получить значение переменной
value, err := client.GetServerVariable(ctx, "max_connections")
fmt.Printf("max_connections: %s\n", value)

// Установить значение переменной
err = client.SetServerVariable(ctx, "max_connections", "200")
```

## Полный пример: Восстановление + Репликация

```go
package main

import (
    "context"
    "fmt"
    "log"
    "time"

    "github.com/spa-skyson/mariadb-restore-operator/pkg/mariadb"
)

func main() {
    ctx := context.Background()

    // 1. Подключаемся к MariaDB
    client, err := mariadb.NewClient(&mariadb.Config{
        Host:     "mariadb-replica",
        Port:     3306,
        User:     "root",
        Password: "password",
    })
    if err != nil {
        log.Fatal(err)
    }
    defer client.Close()

    // 2. Ждем готовности
    fmt.Println("Waiting for MariaDB...")
    if err := client.WaitForReady(ctx, 60*time.Second); err != nil {
        log.Fatal(err)
    }

    // 3. Восстанавливаем базу данных
    fmt.Println("Restoring database...")
    restorer := mariadb.NewRestorer(client)

    err = restorer.Restore(ctx, &mariadb.RestoreOptions{
        Database:                  "trade",
        DumpFilePath:              "/tmp/trade.20251029.sql.gz",
        CreateDatabaseIfNotExists: true,
    })
    if err != nil {
        log.Fatal(err)
    }

    // 4. Настраиваем репликацию
    fmt.Println("Configuring replication...")
    replMgr := mariadb.NewReplicationManager(client)

    err = replMgr.ConfigureReplication(ctx, &mariadb.ReplicationConfig{
        MasterHost:     "external-master.example.com",
        MasterPort:     3306,
        MasterUser:     "replication_user",
        MasterPassword: "replication_password",
        UseGTID:        true,
    })
    if err != nil {
        log.Fatal(err)
    }

    // 5. Проверяем статус репликации
    status, err := replMgr.GetReplicationStatus(ctx)
    if err != nil {
        log.Fatal(err)
    }

    fmt.Println(mariadb.FormatReplicationStatus(status))

    if status.IsHealthy() {
        fmt.Println("✓ Database restored and replication configured successfully!")
    } else {
        log.Fatal("Replication is not healthy")
    }
}
```

## Использование в контроллере

```go
package controllers

import (
    "context"
    "fmt"

    "github.com/spa-skyson/mariadb-restore-operator/pkg/mariadb"
    mariadbv1alpha1 "github.com/spa-skyson/mariadb-restore-operator/api/v1alpha1"
)

func (r *MariaDBRestoreReconciler) restoreDatabase(
    ctx context.Context,
    restore *mariadbv1alpha1.MariaDBRestore,
    dumpPath string,
) error {
    // Получаем пароль из секрета
    password, err := r.getPasswordFromSecret(ctx, restore.Spec.MariaDB.RootPasswordSecret)
    if err != nil {
        return err
    }

    // Создаем клиент
    client, err := mariadb.NewClient(&mariadb.Config{
        Host:     fmt.Sprintf("%s.%s.svc.cluster.local",
            restore.Spec.MariaDB.Name,
            restore.Spec.MariaDB.Namespace),
        Port:     3306,
        User:     "root",
        Password: password,
    })
    if err != nil {
        return fmt.Errorf("failed to create MariaDB client: %w", err)
    }
    defer client.Close()

    // Восстанавливаем базу данных
    restorer := mariadb.NewRestorer(client)
    err = restorer.Restore(ctx, &mariadb.RestoreOptions{
        Database:                  restore.Spec.MariaDB.Database,
        DumpFilePath:              dumpPath,
        CreateDatabaseIfNotExists: true,
    })
    if err != nil {
        return fmt.Errorf("failed to restore database: %w", err)
    }

    // Настраиваем репликацию если требуется
    if restore.Spec.Replication != nil && restore.Spec.Replication.Enabled {
        err = r.configureReplication(ctx, client, restore)
        if err != nil {
            return fmt.Errorf("failed to configure replication: %w", err)
        }
    }

    return nil
}

func (r *MariaDBRestoreReconciler) configureReplication(
    ctx context.Context,
    client *mariadb.Client,
    restore *mariadbv1alpha1.MariaDBRestore,
) error {
    // Получаем пароль мастера из секрета
    masterPassword, err := r.getPasswordFromSecret(ctx,
        restore.Spec.Replication.Master.PasswordSecret)
    if err != nil {
        return err
    }

    replMgr := mariadb.NewReplicationManager(client)

    cfg := &mariadb.ReplicationConfig{
        MasterHost:     restore.Spec.Replication.Master.Host,
        MasterPort:     int(restore.Spec.Replication.Master.Port),
        MasterUser:     restore.Spec.Replication.Master.User,
        MasterPassword: masterPassword,
        UseGTID:        restore.Spec.Replication.UseGTID,
    }

    if !cfg.UseGTID && restore.Spec.Replication.BinlogPosition != nil {
        cfg.BinlogFile = restore.Spec.Replication.BinlogPosition.File
        cfg.BinlogPosition = restore.Spec.Replication.BinlogPosition.Position
    }

    err = replMgr.ConfigureReplication(ctx, cfg)
    if err != nil {
        return err
    }

    // Получаем статус и обновляем CRD
    status, err := replMgr.GetReplicationStatus(ctx)
    if err != nil {
        return err
    }

    restore.Status.ReplicationStatus = &mariadbv1alpha1.ReplicationStatus{
        IORunning:           status.SlaveIORunning,
        SQLRunning:          status.SlaveSQLRunning,
        SecondsBehindMaster: status.SecondsBehindMaster,
        LastError:           status.LastIOError + " " + status.LastSQLError,
    }

    return nil
}
```

## Структура пакета

```
pkg/mariadb/
├── client.go          # Основной клиент
├── restore.go         # Логика восстановления
├── replication.go     # Управление репликацией
├── types.go           # Типы данных
├── utils.go           # Вспомогательные функции
└── README.md          # Этот файл
```

## Best Practices

1. **Всегда закрывайте клиента**:
   ```go
   client, _ := mariadb.NewClient(cfg)
   defer client.Close()
   ```

2. **Используйте context** для отмены операций:
   ```go
   ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
   defer cancel()
   ```

3. **Проверяйте здоровье репликации**:
   ```go
   if !status.IsHealthy() {
       // Обработать ошибку
   }
   ```

4. **Для больших дампов используйте mysql клиент**:
   ```go
   // Быстрее чем построчное чтение
   restorer.RestoreUsingMySQLClient(ctx, opts)
   ```

5. **Логируйте операции**:
   ```go
   logger.Info("Restoring database", "database", opts.Database, "dump", opts.DumpFilePath)
   ```

## Лицензия

MIT
