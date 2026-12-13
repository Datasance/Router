---
title: Router configuration
description: Environment variables, file paths and Edgelet connection settings that the Router wrapper reads, and how SKUPPER_PLATFORM selects the mode.
audience: operator
---

# Router configuration

This page lists every setting the Router wrapper reads: environment variables, fixed paths and the Edgelet connection. The wrapper reads them once, at process start.

## Select the mode

The wrapper reads `SKUPPER_PLATFORM` in `main.go` to choose the mode.

| `SKUPPER_PLATFORM` | Mode | Configuration source |
| --- | --- | --- |
| Unset | Edgelet | Edgelet local API |
| `pot` | Edgelet | Edgelet local API |
| `iofog` | Edgelet | Edgelet local API |
| `kubernetes` | Kubernetes | File at `QDROUTERD_CONF` |
| Any other value | Edgelet | Edgelet local API |

`pot` and `iofog` are aliases for the same code path. There is no separate binary for either.

The `--platform` and `-p` flags don't select the mode. They only set the `platform` field in the site metadata of management records. An unknown value there becomes `kubernetes` in that field and doesn't change the mode.

## Environment variables

| Variable | Default | Used for |
| --- | --- | --- |
| `SKUPPER_PLATFORM` | None (Edgelet mode) | Mode selection. See [Select the mode](#select-the-mode). |
| `QDROUTERD_CONF` | `/tmp/skrouterd.json` | The file the wrapper reads (Kubernetes mode) or writes (Edgelet mode). Keep the default. See [The configuration file path](#the-configuration-file-path). |
| `QDROUTERD_CONF_TYPE` | `json`, set by the wrapper for the child process | The file extension `launch.sh` uses. |
| `QDROUTERD_HOME` | `/home/skrouterd` | Set in the image. |
| `SSL_PROFILE_PATH` | `/etc/skupper-router-certs` | The directory of SSL profile folders. See [Router certificates](certificates.md). |
| `EDGELET_MICROSERVICE_UID` | None. Required in Edgelet mode. | The microservice ID the Edgelet client sends. The process exits at startup when it is empty. |
| `SSL` | `true` | `true` uses HTTPS and WSS to Edgelet. An empty or unparsable value counts as `true`. |

## The configuration file path

The child process doesn't read `QDROUTERD_CONF`. The image's `launch.sh` builds its own path from `QDROUTERD_CONF_TYPE`:

```bash
EXT=${QDROUTERD_CONF_TYPE:-conf}
CONFIG_FILE=/tmp/skrouterd.${EXT}
# if the file exists: exec skrouterd -c "$CONFIG_FILE"
```

The wrapper always passes `QDROUTERD_CONF_TYPE=json`, so `skrouterd` loads `/tmp/skrouterd.json`. That is the default of `QDROUTERD_CONF`. If you set `QDROUTERD_CONF` to another path, the wrapper reads and writes that path, but `skrouterd` still loads `/tmp/skrouterd.json`.

`launch.sh` also sets `HOSTNAME_IP_ADDRESS` from `hostname -i` before it starts `skrouterd`.

## Edgelet connection

In Edgelet mode the wrapper uses the Go SDK client (`github.com/eclipse-iofog/iofog-go-sdk/v3/pkg/microservices`). The client needs the service-account files that Edgelet mounts into the container.

| Path | Contents |
| --- | --- |
| `/var/run/secrets/edgelet.iofog.org/serviceaccount/token` | Bearer token |
| `/var/run/secrets/edgelet.iofog.org/serviceaccount/ca.crt` | CA for the Edgelet TLS listener |

The client calls `edgelet.default.svc.bridge.local` on port `54321`. When that host can't be dialed, it tries `127.0.0.1:54321`. TLS is version 1.2 or later, with the mounted CA in the trust pool. HTTP requests time out after 15 seconds.

Two Edgelet routes are used:

- `GET /v1/microservices/config` returns the router configuration object. See [Router configuration formats](config-format.md).
- `/v1/microservices/control` is a WebSocket that carries a signal when the configuration changes. See [Router hot reload](hot-reload.md#edgelet-mode-updates).

Kubernetes mode uses neither route and doesn't call the Kubernetes API.

## Container

| Item | Value |
| --- | --- |
| Command | `/home/skrouterd/bin/router` |
| User ID | `10000` |
| Child process | `/home/skrouterd/bin/launch.sh`, which runs `skrouterd` |
| Management | AMQP on `localhost:5672`, no TLS |
| Platforms | `linux/amd64`, `linux/arm64` (`Dockerfile`), `linux/arm/v7`, `linux/riscv64` (`Dockerfile.edge`) |

The runtime image is built `FROM scratch`. `Dockerfile.dev` puts the wrapper on top of the upstream skupper-router image for local work and isn't published.
