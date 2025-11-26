# DB Proxy

A lightweight, high-performance TCP proxy designed for zero-downtime PostgreSQL migrations. It sits between your application and the database, allowing you to pause traffic, queue connections, and switch backends atomically.

## Overview

This tool solves the problem of migrating databases without dropping client connections or showing errors to users. When migration mode is enabled, the proxy holds new connections in a queue while existing connections drain or continue. Once the backend switch is complete, queued connections are released to the new database instance.

## Features

-   **Zero-Downtime Switching**: Atomically switch database backends.
-   **Connection Queuing**: Buffers incoming connections during the switch instead of rejecting them.
-   **Admin API**: HTTP interface for controlling the proxy state.
-   **Observability**: Structured logging with Zap.
-   **Graceful Shutdown**: Handles termination signals properly.

## Build

```bash
go build -o bin/db-proxy ./cmd/db-proxy
```

## Usage

Start the proxy by specifying the listen addresses and the initial backend.

```bash
./bin/db-proxy \
  -proxy-addr :5432 \
  -admin-addr :8080 \
  -backend postgres-primary:5432 \
  -auth-token "super-secret-token"
```

### Flags

| Flag          | Default          | Description                                               |
| ------------- | ---------------- | --------------------------------------------------------- |
| `-proxy-addr` | `:5432`          | Address for the proxy to listen on (PostgreSQL protocol). |
| `-admin-addr` | `:8080`          | Address for the HTTP Admin API.                           |
| `-backend`    | `localhost:5432` | Initial PostgreSQL backend address.                       |
| `-auth-token` | `""`             | **Required**. Bearer token for securing the Admin API.    |

## Admin API

The Admin API allows you to control the proxy state. All state-changing endpoints require the `Authorization: Bearer <token>` header.

### Endpoints

#### `GET /health`

Returns 200 OK if the admin server is running.

#### `GET /status`

Returns the current state of the proxy.

```json
{
    "success": true,
    "data": {
        "migrating": false,
        "queued": 0
    }
}
```

#### `POST /pause`

Enables migration mode. New connections will be queued.

```bash
curl -X POST -H "Authorization: Bearer <token>" http://localhost:8080/pause
```

#### `POST /resume`

Disables migration mode and processes the queue. Optionally switches the backend.

**Resume only:**

```bash
curl -X POST -H "Authorization: Bearer <token>" http://localhost:8080/resume
```

**Switch backend and resume:**

```bash
curl -X POST \
  -H "Authorization: Bearer <token>" \
  -d '{"new_backend": "postgres-replica:5432"}' \
  http://localhost:8080/resume
```

## Migration Workflow

To perform a zero-downtime migration:

1.  **Start the proxy** pointing to the old database.
2.  **Prepare the new database** (replication, schema changes, etc.).
3.  **Pause traffic**:
    ```bash
    curl -X POST -H "Authorization: Bearer <token>" http://localhost:8080/pause
    ```
    _At this point, the application hangs slightly for new connections, but no errors are returned._
4.  **Switch and Resume**:
    ```bash
    curl -X POST \
      -H "Authorization: Bearer <token>" \
      -d '{"new_backend": "10.0.0.5:5432"}' \
      http://localhost:8080/resume
    ```
    _The proxy updates the backend address and immediately flushes the queued connections to the new database._

## Architecture

The proxy uses a simple goroutine-per-connection model for active sessions. When in migration mode, a buffered channel acts as a holding queue. A background worker monitors the queue and releases connections once the migration flag is cleared.

-   **Normal Operation**: `Client <-> Proxy <-> Backend` (Direct Copy)
-   **Migration Mode**: `Client -> Proxy -> [Queue]`
