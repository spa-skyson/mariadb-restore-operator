# Reconciliation Safety - Защита от повторного восстановления

## Проблема

При использовании `useTodayBackup: true`, оператор формирует имя файла вида `{prefix}{YYYYMMDD}.gz`.
На следующий день дата изменится, и теоретически оператор мог бы попытаться скачать новый файл.

**Вопрос**: Не попытается ли оператор повторно восстановить базу данных?

## Текущая защита

### 1. Проверка Phase = Ready

В строках 60-63 `mariadbrestore_controller.go`:

```go
if restore.Status.Phase == mariadbv1alpha1.RestorePhaseReady {
    logger.Info("Restore already completed successfully")
    return ctrl.Result{}, nil
}
```

**Это означает**: Если восстановление уже завершено успешно, оператор **НЕ** будет выполнять никаких действий, даже если на следующий день появится новый бэкап.

### 2. Phase = Failed

В строках 66-69:

```go
if restore.Status.Phase == mariadbv1alpha1.RestorePhaseFailed {
    logger.Info("Restore failed, manual intervention required")
    return ctrl.Result{}, nil
}
```

**Это означает**: Если восстановление завершилось с ошибкой, автоматический повтор **НЕ** происходит.

### 3. Status сохраняется в etcd

Kubernetes сохраняет `Status` в etcd. Даже после перезапуска оператора или под с оператором, статус сохранится.

## Поведение в разных сценариях

### ✅ Сценарий 1: Обычная работа (безопасно)

1. День 1: Создается `MariaDBRestore` с `useTodayBackup: true`
2. Оператор скачивает `trade.20251029.gz`
3. Восстанавливает базу
4. Устанавливает `Status.Phase = Ready`
5. **День 2**: В S3 появляется `trade.20251030.gz`
6. Оператор запускает reconcile
7. Видит `Status.Phase = Ready`
8. **НИЧЕГО НЕ ДЕЛАЕТ** ✅

### ✅ Сценарий 2: Перезапуск оператора (безопасно)

1. База восстановлена, `Status.Phase = Ready`
2. Под с оператором перезапускается
3. Оператор запускает reconcile для всех ресурсов
4. Видит `Status.Phase = Ready`
5. **НИЧЕГО НЕ ДЕЛАЕТ** ✅

### ⚠️ Сценарий 3: Изменение Spec (требует внимания)

1. База восстановлена, `Status.Phase = Ready`
2. Пользователь меняет Spec (например, другую базу данных)
3. **ПРОБЛЕМА**: Статус не сбрасывается автоматически
4. Изменения **НЕ ПРИМЕНЯТСЯ**

**Решение**:
- Либо удалить и пересоздать ресурс
- Либо вручную сбросить статус: `kubectl patch mdbr trade-restore --type merge -p '{"status":{"phase":""}}'`

### ⚠️ Сценарий 4: Ручное удаление Status (небезопасно!)

1. База восстановлена, `Status.Phase = Ready`
2. Администратор делает: `kubectl edit mdbr trade-restore` и удаляет весь `.status`
3. Оператор увидит пустой статус
4. **НАЧНЕТ ВОССТАНОВЛЕНИЕ ЗАНОВО** ⚠️

**Решение**: Не удалять статус вручную!

## Улучшения безопасности

Для еще большей надежности можно добавить:

### 1. Immutable Spec после завершения

Добавить webhook, который запретит изменение Spec после `Status.Phase = Ready`:

```go
// ValidateUpdate запрещает изменение Spec после успешного завершения
func (r *MariaDBRestore) ValidateUpdate(old runtime.Object) error {
    oldRestore := old.(*MariaDBRestore)

    if oldRestore.Status.Phase == RestorePhaseReady {
        if !reflect.DeepEqual(r.Spec, oldRestore.Spec) {
            return fmt.Errorf("cannot modify Spec after restore completed successfully")
        }
    }

    return nil
}
```

### 2. Сохранение хеша Spec в Status

Добавить в `MariaDBRestoreStatus`:

```go
type MariaDBRestoreStatus struct {
    // ...

    // SpecHash - SHA256 хеш Spec, с которым было выполнено восстановление
    SpecHash string `json:"specHash,omitempty"`
}
```

Проверять в reconcile:

```go
func (r *MariaDBRestoreReconciler) Reconcile(ctx context.Context, req ctrl.Request) {
    // ...

    if restore.Status.Phase == RestorePhaseReady {
        currentHash := hashSpec(restore.Spec)
        if restore.Status.SpecHash != currentHash {
            logger.Warn("Spec changed after restore completed, ignoring changes")
        }
        return ctrl.Result{}, nil
    }
}
```

### 3. Добавить Condition "Completed"

В `MariaDBRestoreStatus.Conditions`:

```go
{
    Type: "Completed",
    Status: "True",
    Reason: "RestoreSuccessful",
    Message: "Database restored from backup trade.20251029.gz",
    LastTransitionTime: metav1.Now()
}
```

Проверять в reconcile:

```go
if meta.IsStatusConditionTrue(restore.Status.Conditions, "Completed") {
    return ctrl.Result{}, nil
}
```

## Рекомендации по использованию

### ✅ Best Practices

1. **Создавайте ресурс один раз**
   - После успешного восстановления оставьте ресурс как есть
   - Не изменяйте Spec

2. **Для нового восстановления создайте новый ресурс**
   ```bash
   # Неправильно: изменять существующий
   kubectl edit mdbr trade-restore

   # Правильно: создать новый
   kubectl apply -f trade-restore-20251030.yaml
   ```

3. **Мониторьте статус**
   ```bash
   # Проверяйте, что Phase = Ready
   kubectl get mdbr -n mariadb

   # Проверяйте имя скачанного файла
   kubectl get mdbr trade-restore -n mariadb -o jsonpath='{.status.backupFile}'
   ```

4. **Используйте конкретное имя файла для критичных восстановлений**
   ```yaml
   # Вместо useTodayBackup: true
   s3:
     fileName: "trade.20251029.sql.gz"  # Конкретный файл
   ```

### ⚠️ Что НЕ делать

1. ❌ **Не удаляйте Status вручную**
   ```bash
   # Опасно!
   kubectl patch mdbr trade-restore --type merge -p '{"status":null}'
   ```

2. ❌ **Не изменяйте Spec после успешного восстановления**
   - Изменения не применятся (Phase уже Ready)
   - Создайте новый ресурс вместо этого

3. ❌ **Не используйте useTodayBackup для долгоживущих ресурсов**
   - Используйте конкретное имя файла
   - Или создавайте новый ресурс каждый день

## Автоматизация

### CronJob для ежедневного восстановления

Если нужно восстанавливать базу каждый день:

```yaml
apiVersion: batch/v1
kind: CronJob
metadata:
  name: daily-restore
  namespace: mariadb
spec:
  schedule: "0 2 * * *"  # Каждый день в 2:00
  jobTemplate:
    spec:
      template:
        spec:
          serviceAccountName: restore-creator
          containers:
          - name: create-restore
            image: bitnami/kubectl:latest
            command:
            - /bin/sh
            - -c
            - |
              DATE=$(date +%Y%m%d)
              cat <<EOF | kubectl apply -f -
              apiVersion: mariadb.fwz.ru/v1alpha1
              kind: MariaDBRestore
              metadata:
                name: trade-restore-$DATE
                namespace: mariadb
              spec:
                mariadb:
                  name: mariadb-replica
                  namespace: mariadb
                  database: trade
                  rootPasswordSecret:
                    name: mariadb-root
                    key: password
                s3:
                  bucket: backup
                  endpoint: s3.home.fwz.ru
                  region: ru-1
                  useTodayBackup: true
                  backupPrefix: "trade."
                  credentialsSecret:
                    name: s3-credentials
                replication:
                  enabled: true
                  master:
                    host: 192.168.1.100
                    port: 3306
                    user: replication_user
                    passwordSecret:
                      name: replication-credentials
                      key: password
                  useGTID: true
              EOF
          restartPolicy: OnFailure
```

## Выводы

### Безопасно ли использовать useTodayBackup?

**ДА**, безопасно, потому что:

1. ✅ После `Phase = Ready` оператор больше ничего не делает
2. ✅ Status сохраняется в etcd и переживает перезапуски
3. ✅ Даже если на следующий день появится новый бэкап, оператор его проигнорирует

### Когда может произойти повторное восстановление?

Только если:
1. Вручную удалить или сбросить Status
2. Создать новый ресурс MariaDBRestore
3. Вручную изменить Phase в Status на пустой или Pending

### Рекомендация

Для production использования рекомендуется:
- Использовать конкретное имя файла вместо `useTodayBackup`
- Или создавать новый ресурс каждый день с уникальным именем
- Реализовать webhook для immutable Spec (будущее улучшение)
