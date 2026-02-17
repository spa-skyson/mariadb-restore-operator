# Quick Start Guide

## Prerequisites

- Go 1.23+ installed
- Kubernetes cluster access
- kubectl configured
- MariaDB instance running
- S3-compatible storage with backup files

## Installation

### 1. Build the Operator

```bash
cd operator

# Build binary
make build

# Verify build
./bin/manager --help
```

### 2. Install CRDs

```bash
# Install Custom Resource Definitions
make install

# Verify CRD installation
kubectl get crd mariadbrestores.mariadb.fwz.ru
```

### 3. Create Secrets

Create the necessary secrets for S3 and MariaDB access:

```bash
# S3 credentials
kubectl create secret generic s3-credentials \
  --from-literal=access-key-id=YOUR_ACCESS_KEY \
  --from-literal=secret-access-key=YOUR_SECRET_KEY \
  -n mariadb

# MariaDB root password
kubectl create secret generic mariadb-root \
  --from-literal=password=YOUR_MARIADB_ROOT_PASSWORD \
  -n mariadb

# Replication user password (if using replication)
kubectl create secret generic replication-credentials \
  --from-literal=password=YOUR_REPLICATION_PASSWORD \
  -n mariadb
```

### 4. Run the Operator

#### Option A: Run Locally (for development)

```bash
# Run operator locally, connecting to cluster via kubeconfig
make run
```

#### Option B: Deploy to Cluster

```bash
# Build and push Docker image
make docker-build IMG=your-registry/mariadb-restore-operator:v1.0.0
make docker-push IMG=your-registry/mariadb-restore-operator:v1.0.0

# Deploy to cluster
make deploy IMG=your-registry/mariadb-restore-operator:v1.0.0
```

## Usage Examples

### Example 1: Simple Restore (No Replication)

```yaml
# restore-simple.yaml
apiVersion: mariadb.fwz.ru/v1alpha1
kind: MariaDBRestore
metadata:
  name: simple-restore
  namespace: mariadb
spec:
  mariadb:
    name: mariadb-replica
    namespace: mariadb
    database: myapp
    rootPasswordSecret:
      name: mariadb-root
      key: password
  s3:
    bucket: backup
    endpoint: s3.home.fwz.ru
    region: ru-1
    fileName: myapp.20251029.sql.gz  # Specific file
    credentialsSecret:
      name: s3-credentials
```

Apply:
```bash
kubectl apply -f restore-simple.yaml
```

### Example 2: Restore with Automatic Date Selection

```yaml
# restore-auto-date.yaml
apiVersion: mariadb.fwz.ru/v1alpha1
kind: MariaDBRestore
metadata:
  name: trade-restore-today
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
    useTodayBackup: true          # Use today's backup
    backupPrefix: "trade."        # trade.20251029.gz
    credentialsSecret:
      name: s3-credentials
```

### Example 3: Restore + GTID Replication

```yaml
# restore-with-gtid.yaml
apiVersion: mariadb.fwz.ru/v1alpha1
kind: MariaDBRestore
metadata:
  name: trade-restore-replica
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
    useGTID: true                 # Use GTID-based replication
```

### Example 4: Restore + Binlog Position Replication

```yaml
# restore-with-binlog.yaml
apiVersion: mariadb.fwz.ru/v1alpha1
kind: MariaDBRestore
metadata:
  name: trade-restore-binlog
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
    fileName: trade.20251029.sql.gz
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
    useGTID: false                # Use binlog position
    binlogPosition:
      file: mysql-bin.000123
      position: 45678
```

## Monitoring

### Check Restore Status

```bash
# List all restores
kubectl get mariadbrestore -n mariadb

# Short form
kubectl get mdbr -n mariadb

# Detailed view
kubectl describe mariadbrestore trade-restore -n mariadb

# Watch status changes
kubectl get mdbr -n mariadb -w
```

### Example Output

```
NAME             PHASE       DATABASE   REPLICATION   AGE
trade-restore    Ready       trade      true          5m
simple-restore   Restoring   myapp      false         2m
```

### Check Detailed Status

```bash
kubectl get mariadbrestore trade-restore -n mariadb -o yaml
```

Look for:
- `status.phase` - Current phase (Pending, Downloading, Restoring, ConfiguringReplication, Ready, Failed)
- `status.backupFile` - Name of downloaded backup
- `status.backupSize` - Size of backup
- `status.message` - Human-readable status message
- `status.replicationStatus` - Replication health (if enabled)
  - `ioRunning` - IO thread status
  - `sqlRunning` - SQL thread status
  - `secondsBehindMaster` - Replication lag

### Check Operator Logs

```bash
# If running locally
# Logs will appear in terminal

# If deployed to cluster
kubectl logs -f deployment/mariadb-restore-operator-controller-manager \
  -n mariadb-restore-operator-system
```

## Phases Explained

1. **Pending** - Resource created, waiting to start
2. **Downloading** - Downloading backup from S3
3. **Restoring** - Restoring database from dump
4. **ConfiguringReplication** - Setting up replication (if enabled)
5. **Ready** - All operations completed successfully
6. **Failed** - An error occurred (check `status.message`)

## Troubleshooting

### Restore Stuck in Downloading

```bash
# Check S3 credentials
kubectl get secret s3-credentials -n mariadb -o yaml

# Check operator logs for S3 errors
kubectl logs -f deployment/mariadb-restore-operator-controller-manager
```

### Restore Failed

```bash
# Get error message
kubectl get mdbr trade-restore -n mariadb -o jsonpath='{.status.message}'

# Check events
kubectl describe mdbr trade-restore -n mariadb | grep Events -A 10
```

### Replication Not Working

```bash
# Check replication status in CRD
kubectl get mdbr trade-restore -n mariadb -o jsonpath='{.status.replicationStatus}' | jq

# Connect to MariaDB and check manually
kubectl exec -it mariadb-replica-0 -n mariadb -- mysql -u root -p
> SHOW SLAVE STATUS\G
```

### MariaDB Not Ready

```bash
# Check if MariaDB pods are running
kubectl get pods -n mariadb -l app.kubernetes.io/name=mariadb

# Check MariaDB service
kubectl get svc mariadb-replica -n mariadb

# Operator waits up to 5 minutes for MariaDB readiness
```

## Cleanup

### Delete a Restore Resource

```bash
# This only deletes the CRD instance, not the restored data
kubectl delete mariadbrestore trade-restore -n mariadb
```

### Uninstall Operator

```bash
# If deployed to cluster
make undeploy

# Uninstall CRDs
make uninstall

# Delete secrets
kubectl delete secret s3-credentials mariadb-root replication-credentials -n mariadb
```

## Development

### Run Tests

```bash
make test
```

### Generate Manifests

```bash
# After modifying types.go
make manifests
make generate
```

### Format Code

```bash
make fmt
```

### Vet Code

```bash
make vet
```

## Advanced Configuration

### Custom Staging Storage

For large backups, specify custom PVC for staging:

```yaml
spec:
  stagingStorage:
    size: "50Gi"
    storageClassName: fast-ssd
```

### TLS Configuration for S3

```yaml
spec:
  s3:
    tls:
      enabled: true
      insecureSkipVerify: false  # Verify certificates
```

## File Naming Convention

For automatic date-based backups:
- Format: `{prefix}{YYYYMMDD}.{extension}`
- Example: `trade.20251029.gz`
- Prefix: `trade.`
- Date: `20251029` (October 29, 2025)
- Extension: `.gz`

## Getting Help

- Check BUILD_SUMMARY.md for architecture details
- Check README.md for package-specific documentation
- Review sample manifests in config/samples/
- Check operator logs for detailed error messages

## Best Practices

1. **Always use GTID replication** when possible (more reliable)
2. **Test restores in development** before production
3. **Monitor replication lag** via `status.replicationStatus.secondsBehindMaster`
4. **Keep secrets secure** - use sealed-secrets or external secret managers
5. **Use specific filenames** for critical restores (not auto-date)
6. **Verify backups exist** in S3 before creating restore
7. **Clean up old restore resources** after successful completion
