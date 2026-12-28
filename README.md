# wait-for-pg

A tiny CLI that waits until a PostgreSQL database accepts connections.

Use it in scripts, CI pipelines, Docker Compose or Kubernetes init containers to delay a dependent service until the database is actually ready, not only until its port is open: `wait-for-pg` logs in with real credentials and pings the database.

- Exit code `0`: the database is ready
- Exit code `1`: the database still was not ready after all retries

## Flags

| Flag         | Default    | Environment fallback | Description                                                                         |
| ------------ | ---------- | -------------------- | ----------------------------------------------------------------------------------- |
| `--host`     | `localhost`| `PGHOST`             | Database host                                                                       |
| `--port`     | `5432`     | `PGPORT`             | Database port                                                                       |
| `--user`     |            | `PGUSER`             | Database user (required: the flag or the variable)                                  |
| `--password` |            | `PGPASSWORD`         | Database password                                                                   |
| `--dbname`   |            | `PGDATABASE`         | Database name                                                                       |
| `--sslmode`  | `require`  |                      | SSL mode: `disable`, `allow`, `prefer`, `require`, `verify-ca` or `verify-full`     |
| `--retry`    | `1`        |                      | Number of connection attempts (at least 1)                                          |
| `--sleep`    | `1`        |                      | Seconds to wait before each attempt                                                 |

A flag that is not given falls back to its standard PostgreSQL environment variable, so credentials don't have to appear on the command line. Values may contain spaces, quotes and other special characters.

Each attempt has a 1 second connection timeout, so with a single host the total wait is at most about `retry × (sleep + 1)` seconds. With `--sslmode=prefer` or `allow` an attempt can take up to 2 seconds (lib/pq retries with the other SSL setting), and with several hosts in `PGHOST` the timeout applies to each host. On `SIGINT` or `SIGTERM` (for example when a pod is deleted) it stops waiting immediately and exits with `1`.

## Usage

### Binary

Download a release from the [releases page](https://github.com/mxssl/wait-for-pg/releases):

```sh
wget https://github.com/mxssl/wait-for-pg/releases/download/v1.1.0/wait-for-pg-linux-amd64.tar.gz
tar xvzf wait-for-pg-linux-amd64.tar.gz
sudo install wait-for-pg /usr/local/bin/wait-for-pg
rm wait-for-pg wait-for-pg-linux-amd64.tar.gz

wait-for-pg check \
  --host postgres.example.com \
  --port 5432 \
  --user pguser \
  --password pgpass \
  --dbname dbname \
  --sslmode disable \
  --retry 10 \
  --sleep 2
```

Or install it with Go:

```sh
go install github.com/mxssl/wait-for-pg@latest
```

### Docker

```sh
docker run --rm mxssl/wait-for-pg:v1.1.0 \
  wait-for-pg check \
    --host postgres.example.com \
    --port 5432 \
    --user pguser \
    --password pgpass \
    --dbname dbname \
    --sslmode disable \
    --retry 10 \
    --sleep 2
```

The image is built on [distroless](https://github.com/GoogleContainerTools/distroless) (`static-debian13:nonroot`): it contains only the `wait-for-pg` binary and CA certificates, has no shell and runs as a non-root user (UID `65532`). Call the binary directly rather than through `sh -c`.

> [!IMPORTANT]
> Images up to `v1.0.6` were based on Alpine and ran as root. If you run the image through `sh -c` (as an older version of this README suggested), switch to calling `wait-for-pg` directly before upgrading.

### Docker Compose

```yaml
services:
  postgres:
    image: postgres:17
    environment:
      POSTGRES_USER: pguser
      POSTGRES_PASSWORD: pgpass
      POSTGRES_DB: dbname

  wait-for-pg:
    image: mxssl/wait-for-pg:v1.1.0
    command:
      - wait-for-pg
      - check
      - --host=postgres
      - --user=pguser
      - --password=pgpass
      - --dbname=dbname
      - --sslmode=disable
      - --retry=30
      - --sleep=2

  app:
    image: myapp:latest
    depends_on:
      wait-for-pg:
        condition: service_completed_successfully
```

### Kubernetes init container

Run `wait-for-pg` as an init container so your application only starts once PostgreSQL is ready. Kubernetes runs init containers to completion before starting the app containers, and restarts the init container (according to the pod's `restartPolicy`) if it exits with `1`.

Keep the credentials in a Secret:

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: pg-credentials
type: Opaque
stringData:
  PGHOST: postgres-service
  PGPORT: "5432"
  PGUSER: pguser
  PGPASSWORD: pgpass
  PGDATABASE: dbname
```

Then reference it from the Deployment:

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: myapp
spec:
  replicas: 1
  selector:
    matchLabels:
      app: myapp
  template:
    metadata:
      labels:
        app: myapp
    spec:
      initContainers:
        - name: wait-for-pg
          image: mxssl/wait-for-pg:v1.1.0
          # Host, port, user, password and database come from the PG* variables in the Secret
          command: ["wait-for-pg", "check", "--sslmode=disable", "--retry=30", "--sleep=2"]
          envFrom:
            - secretRef:
                name: pg-credentials
          securityContext:
            runAsNonRoot: true
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities:
              drop: ["ALL"]
          resources:
            requests:
              cpu: 10m
              memory: 16Mi
            limits:
              memory: 64Mi
      containers:
        - name: myapp
          image: myapp:latest
          envFrom:
            - secretRef:
                name: pg-credentials
```

Notes:

- `wait-for-pg` reads the standard `PGHOST`, `PGPORT`, `PGUSER`, `PGPASSWORD` and `PGDATABASE` variables, so the password never appears in the pod spec or the process arguments. Avoid libpq variables that lib/pq doesn't implement, such as `PGREQUIREAUTH`, `PGCHANNELBINDING` or `PGGSSENCMODE`: if one is set, every attempt fails.
- If your Secret uses different key names, map them with `env` and pass them as flags instead. Kubernetes expands `$(VAR)` in `command` and `args` itself, so no shell is needed:

  ```yaml
  env:
    - name: DB_HOST
      valueFrom:
        secretKeyRef: {name: db, key: host}
  command: ["wait-for-pg", "check", "--host=$(DB_HOST)", "--retry=30"]
  ```

- If the Secret doesn't exist, the pod stays in `CreateContainerConfigError`. A `$(VAR)` whose variable is not defined is passed through as literal text, so an error mentioning a host like `$(DB_HOST)` means the variable is missing.

## Build

```sh
make test
docker build -t wait-for-pg .
```
