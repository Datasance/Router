---
title: Router hot reload
description: How the Router wrapper starts skrouterd in each mode, which configuration changes it applies to the running router, and how the process exits.
audience: operator
---

# Router hot reload

This page describes how the Router wrapper starts `skrouterd` in Edgelet mode and in Kubernetes mode, and what happens to a configuration change while the router runs. The short version: TCP listeners and TCP connectors change live, certificates of existing SSL profiles reload live, and everything else needs a restart.

```text
router (the wrapper, container main process)
  ├── Edgelet control WebSocket     (Edgelet mode)
  ├── watch QDROUTERD_CONF          (Kubernetes mode)
  ├── watch SSL_PROFILE_PATH        (both modes)
  └── launch.sh → skrouterd -c /tmp/skrouterd.json
```

## Edgelet mode startup

```mermaid
sequenceDiagram
  participant W as router
  participant E as Edgelet :54321
  participant F as /tmp/skrouterd.json
  participant S as skrouterd

  W->>E: GET /v1/microservices/config
  E-->>W: data.config object
  W->>E: WSS /v1/microservices/control
  W->>F: write skrouterd JSON array
  W->>S: launch.sh (QDROUTERD_CONF_TYPE=json)
  Note over W,S: SSL directory watch starts in parallel
```

1. The wrapper creates the Edgelet client. An empty `EDGELET_MICROSERVICE_UID` stops the process here.
2. It fetches the configuration object with `GET /v1/microservices/config`. It makes up to 5 attempts, with pauses of 1, 2, 3 and 4 seconds. If all 5 fail, the process exits. The error says whether the service-account files were missing or unreadable, Edgelet returned an error, or the requests failed.
3. It opens the control WebSocket (`wss://`, or `ws://` when `SSL=false`) in the background and doesn't wait for it. The client reconnects without end, with a delay that starts at 1 second and doubles up to 30 seconds. It buffers up to 5 signals.
4. It creates the directory of `QDROUTERD_CONF` (mode `0755`), writes the `skrouterd` file (mode `0644`) and starts `launch.sh` with `QDROUTERD_CONF` and `QDROUTERD_CONF_TYPE=json` added to the environment.
5. It starts the SSL profile watcher. See [Router certificates](certificates.md).
6. It waits for the child to exit or for a control signal.

`skrouterd` reads the file once, when it starts. It doesn't watch the file, and the wrapper doesn't restart it.

### Edgelet mode updates

Edgelet sends a binary WebSocket message whose first byte is `0x0C`. The client passes that signal to the wrapper and writes `0x0B` back as an acknowledgement. It ignores messages with any other first byte. When the socket drops, the client reconnects on its own.

For each signal the wrapper:

1. Starts from an empty configuration.
2. Fetches the object from `GET /v1/microservices/config`, with the same 5 attempts.
3. Applies the bridge differences. See [Bridge update](#bridge-update).

A failed fetch or update is logged, and the wrapper waits for the next signal. Nothing retries a failed update on a timer. A signal that arrives before `skrouterd` accepts AMQP connections on port `5672` fails and isn't applied until a later signal.

## Kubernetes mode startup

```mermaid
sequenceDiagram
  participant Op as Operator ConfigMap
  participant F as QDROUTERD_CONF
  participant W as router
  participant S as skrouterd

  Op->>F: mount array JSON
  W->>F: read, retry up to 30 times if missing
  W->>S: launch.sh -c /tmp/skrouterd.json
  Note over W,F: fsnotify on the parent directory
  Op->>F: replace file contents
  W->>S: AMQP delete and create TCP bridges
```

1. The wrapper reads `QDROUTERD_CONF`. While the file doesn't exist, it tries again once a second, up to 30 attempts. Any other read error, or a file still missing after that, stops the process.
2. It parses the `skrouterd` array. A parse error stops the process before `skrouterd` starts.
3. It starts `launch.sh`. It doesn't create or change the file.
4. It watches the parent directory of `QDROUTERD_CONF`, and creates that directory if it is missing.
5. It starts the SSL profile watcher.
6. It waits for the child to exit.

The wrapper doesn't call the Kubernetes API or Edgelet in this mode. In CI, the Docker smoke test bind-mounts `test/smoke-skrouterd.json` read-only at `/tmp/skrouterd.json` with `SKUPPER_PLATFORM=kubernetes`.

### File watch

The watcher reacts to `Create` and `Write` events whose path is exactly `QDROUTERD_CONF`. It ignores other files in the directory. Events are debounced for 500 milliseconds, so a burst of writes leads to one read. An empty file and a file that is missing at read time are ignored.

<!-- TODO(verify): the operator mounts the router ConfigMap as a volume at /tmp. Kubelet updates a ConfigMap volume by swapping the ..data symlink, so the event names are /tmp/..data and /tmp/..data_tmp, not /tmp/skrouterd.json. Engineer to confirm that a ConfigMap update reaches this watcher. -->

The wrapper compares the new content with the last content it applied. Identical content does nothing. Different content is parsed and passed to the [bridge update](#bridge-update). After a successful update, the new content becomes the last applied content. After a failure it stays at the previous content, so a later write of the same new content is tried again. Nothing retries a failure without a new file event.

## Bridge update

The bridge update is the same in both modes. The wrapper opens `amqp://localhost:5672` without TLS and changes only TCP bridges:

1. It queries `io.skupper.router.tcpConnector` and `io.skupper.router.tcpListener` in the running router.
2. It compares that live set with the bridges in the new configuration.
3. It deletes removed connectors, then removed listeners.
4. It creates added connectors, then added listeners.
5. In Edgelet mode only, it writes `QDROUTERD_CONF` from the configuration it held before this update, then keeps the new configuration in memory.

Two endpoints with the same name are the same when host, port, address, `siteID`, `processId` and `verifyHostname` match. An empty host matches `0.0.0.0` and `::`. A missing `verifyHostname` matches `true`. A changed endpoint is deleted and created again.

`sslProfile` on a TCP listener or connector isn't part of that comparison. A change to that field alone isn't sent to the router.

These parts of the configuration are kept in memory and aren't sent to the router:

- the `router` entity (`id`, `mode` and the other router attributes)
- AMQP `listener` and `connector` entities
- addresses, log modules and the site
- new or removed `sslProfile` entities

### The file write in Edgelet mode

The write in step 5 uses the configuration from before the update, so the file on disk is one update behind. The next update, or a certificate scan, writes the newer configuration. This doesn't affect the running router, because `skrouterd` doesn't read the file again. When the container starts again, the wrapper fetches the configuration from Edgelet and writes a fresh file before `skrouterd` starts. `/tmp` doesn't survive a new container.

A change to listeners, connectors, the router entity, addresses or log modules therefore takes effect at the next container start.

In Kubernetes mode the wrapper never writes the file. The mounted file stays under the operator's control.

## AMQP management

Each update opens a new connection to `amqp://localhost:5672`, with a session, a dynamic reply address and a sender to `$management`. Create, update, delete and query requests time out after 5 seconds. On connect, the wrapper finds the local router with a query on `io.skupper.router.router`, which must return exactly one record.

| Change | Operation | Entity type |
| --- | --- | --- |
| TCP connector removed or replaced | `DELETE` | `io.skupper.router.tcpConnector` |
| TCP listener removed or replaced | `DELETE` | `io.skupper.router.tcpListener` |
| TCP connector added or replaced | `CREATE` | `io.skupper.router.tcpConnector` |
| TCP listener added or replaced | `CREATE` | `io.skupper.router.tcpListener` |
| Certificate files changed for an existing profile | `UPDATE` | `io.skupper.router.sslProfile` |

Deletes run before creates. The first management error stops the rest of that update. The wrapper replaces its in-memory configuration only after the bridge update, and in Edgelet mode the file write, succeed.

## Process exit

`launch.sh` replaces itself with `skrouterd`. When `skrouterd` exits, the wrapper exits with status `0`, whether the child failed or not. A failure inside the start step, such as a configuration file the wrapper can't write in Edgelet mode, is logged and also ends the process with status `0`.

These failures before the start step end the process with a non-zero status:

- Kubernetes mode: the file is still missing after 30 attempts, can't be read, or doesn't parse.
- Edgelet mode: the client can't be created, or the first configuration fetch fails 5 times.

A later management or watch error is logged and doesn't stop the process.

`launch.sh` and `skrouterd` write to standard output and standard error. The wrapper copies both, line by line, to its own standard output.

## Source map

| Behaviour | Code |
| --- | --- |
| Mode switch, Edgelet loop, Kubernetes loop, fetch retries | `main.go` |
| `SKUPPER_PLATFORM` | `internal/config/platform.go` |
| `QDROUTERD_CONF`, `SSL_PROFILE_PATH` | `internal/config/env.go` |
| Write the array, start `launch.sh`, bridge update, SSL reload | `internal/router/router.go` |
| Parse and compare configurations | `internal/qdr/qdr.go` |
| AMQP management client | `internal/qdr/amqp_mgmt.go`, `internal/qdr/messaging.go` |
| Configuration file watch | `internal/watch/config.go` |
| SSL directory watch | `internal/watch/ssl.go` |
| Child process | `internal/exec/exec.go`, `scripts/launch.sh` |
| Edgelet HTTP and WebSocket client | `github.com/eclipse-iofog/iofog-go-sdk/v3/pkg/microservices` |
