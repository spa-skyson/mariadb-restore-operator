# CRD Warnings - Пояснение

## Предупреждения при установке CRD

При применении CRD вы можете видеть:

```
Warning: unrecognized format "int32"
Warning: unrecognized format "int64"
customresourcedefinition.apiextensions.k8s.io/mariadbrestores.mariadb.fwz.ru created
```

## ✅ Это НЕ ошибка!

- CRD создан успешно
- Всё работает корректно
- Валидация полей работает
- Оператор функционирует нормально

## Почему возникают?

### Техническая причина

Controller-gen (генератор CRD от Kubernetes) генерирует OpenAPI v3 схему с форматами:
- `format: int32` для полей типа `int32`
- `format: int64` для полей типа `int64`

Эти форматы **валидны в OpenAPI v3**, но некоторые версии Kubernetes API server их не распознают и выдают предупреждение.

### Где эти поля в нашем CRD?

```go
// api/v1alpha1/mariadbrestore_types.go

type MasterConfig struct {
    Port int32 `json:"port,omitempty"`  // ← int32 = format: int32
}

type BinlogPosition struct {
    Position int64 `json:"position"`     // ← int64 = format: int64
}

type ReplicationStatus struct {
    SecondsBehindMaster *int64 `json:"secondsBehindMaster,omitempty"` // ← int64
}
```

### Что происходит?

1. Controller-gen видит `int32` и добавляет в CRD:
   ```yaml
   port:
     type: integer
     format: int32  # ← это предупреждение
   ```

2. Kubernetes API server не понимает `format: int32` (хотя это валидный OpenAPI)

3. API server выдает warning, но **продолжает работать**, используя просто `type: integer`

## Влияние на работу

### ✅ Что работает нормально:

- ✅ CRD установлен
- ✅ Поля определены как `integer`
- ✅ Валидация работает (проверка что значение - число)
- ✅ Оператор читает и пишет значения корректно
- ✅ API работает полностью

### ❌ Что НЕ работает:

- ❌ Нет проверки диапазона значений (но это редко нужно)
  - int32: -2,147,483,648 до 2,147,483,647
  - int64: -9,223,372,036,854,775,808 до 9,223,372,036,854,775,807

Например, можно установить port: 99999999999 (больше int32), и Kubernetes это примет, но при чтении в Go оно будет обрезано до int32.

На практике это **никогда не проблема** для наших полей:
- `port` - реальные порты: 1-65535
- `position` - binlog позиция, всегда валидна
- `secondsBehindMaster` - задержка репликации в секундах

## Решения

### Решение 1: Игнорировать (рекомендуется) ✅

Просто игнорируйте warnings. Это косметическая проблема.

**Плюсы:**
- Ничего не нужно делать
- CRD остается как есть после генерации
- При обновлении типов просто `make manifests`

**Минусы:**
- Видны warnings при каждом apply

---

### Решение 2: Убрать format из CRD 🔧

После генерации CRD, удалить строки с format:

```bash
./scripts/fix-crd-warnings.sh
```

Или вручную:
```bash
sed -i '/format: int32/d' config/crd/bases/mariadb.fwz.ru_mariadbrestores.yaml
sed -i '/format: int64/d' config/crd/bases/mariadb.fwz.ru_mariadbrestores.yaml
```

**Плюсы:**
- Нет warnings

**Минусы:**
- Нужно делать после каждого `make manifests`
- Немного теряется семантика (но не функциональность)

---

### Решение 3: Использовать int вместо int32/int64

Изменить типы в Go:

```go
// Было:
type MasterConfig struct {
    Port int32 `json:"port,omitempty"`
}

// Стало:
type MasterConfig struct {
    Port int `json:"port,omitempty"`  // просто int
}
```

**Плюсы:**
- Нет warnings
- Не нужно редактировать CRD после генерации

**Минусы:**
- Теряется точность определения размера типа
- На 32-битных системах int = int32, на 64-битных int = int64
- Для наших полей не критично, но менее явно

---

### Решение 4: Обновить Kubernetes

В новых версиях Kubernetes (1.27+) эти форматы поддерживаются лучше.

---

## Рекомендация

**Для production: Решение 1 (игнорировать)**

Причины:
1. ✅ Не влияет на работу
2. ✅ Не требует дополнительных действий
3. ✅ CRD генерируется правильно
4. ✅ Поддерживается при обновлениях

Если warnings сильно мешают (например, в CI/CD), используйте Решение 2.

## Проверка что всё работает

```bash
# CRD установлен
kubectl get crd mariadbrestores.mariadb.fwz.ru

# API ресурс доступен
kubectl api-resources | grep mariadbrestore

# Можно создать ресурс
kubectl apply -f config/samples/restore-with-replication.yaml

# Проверить структуру
kubectl explain mariadbrestore.spec.replication.master.port
```

Ожидаемый вывод для последней команды:
```
FIELD: port <integer>
  Port - порт мастера
```

Как видите, `port` определен как `<integer>` - всё работает! ✅

## FAQ

**Q: Это ошибка в нашем коде?**
A: Нет, это особенность взаимодействия controller-gen и Kubernetes API server.

**Q: Нужно ли что-то исправлять?**
A: Нет, если вас не смущают warnings в выводе.

**Q: Повлияет ли это на оператор?**
A: Нет, оператор будет работать абсолютно нормально.

**Q: Это будет в production?**
A: Да, warnings будут видны при каждом `kubectl apply -f crd.yaml`, но CRD работает корректно.

**Q: Можно ли подавить warnings?**
A: Да, используйте `./scripts/fix-crd-warnings.sh` после `make manifests`.

## Ссылки

- [Kubernetes Issue: int32/int64 format](https://github.com/kubernetes/kubernetes/issues/108768)
- [Controller-gen Documentation](https://book.kubebuilder.io/reference/markers/crd-validation.html)
- [OpenAPI v3 Data Types](https://swagger.io/specification/#data-types)

---

## TL;DR

✅ **Warnings можно игнорировать**

Они не влияют на работу оператора. CRD создан, поля работают, оператор функционирует.

Если хочется убрать warnings:
```bash
./scripts/fix-crd-warnings.sh
kubectl apply -f config/crd/bases/mariadb.fwz.ru_mariadbrestores.yaml
```
