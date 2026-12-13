---
title: Router configuration formats
description: The two JSON shapes the Router wrapper handles, the Edgelet configuration object and the skrouterd file, and how one maps to the other.
audience: operator
---

# Router configuration formats

The Router wrapper handles two JSON documents. Edgelet mode receives a configuration object from Edgelet and writes a `skrouterd` file from it. Kubernetes mode reads the `skrouterd` file that the operator mounts. `skrouterd` only ever loads the file.

## Edgelet configuration object

In Edgelet mode, `GET /v1/microservices/config` returns an envelope. The client reads `data.config`, which is a JSON object or a string that holds a JSON object, and decodes it into the wrapper's `router.Config`. Top-level keys are the Go field names, matched without regard to case. Nested entities use the skupper-router attribute names.

```json
{
  "Metadata": {
    "id": "edge-1",
    "mode": "edge",
    "helloMaxAgeSeconds": "3"
  },
  "SslProfiles": {
    "skupper-internal": {
      "name": "skupper-internal",
      "caCertFile": "/etc/skupper-router-certs/skupper-internal/ca.crt",
      "certFile": "/etc/skupper-router-certs/skupper-internal/tls.crt",
      "privateKeyFile": "/etc/skupper-router-certs/skupper-internal/tls.key"
    }
  },
  "Listeners": {
    "amqp": {
      "name": "amqp",
      "host": "0.0.0.0",
      "port": 5672,
      "role": "normal"
    }
  },
  "Connectors": {},
  "Addresses": {},
  "LogConfig": {
    "DEFAULT": { "module": "DEFAULT", "enable": "info+" }
  },
  "SiteConfig": {
    "name": "site-a",
    "platform": "pot"
  },
  "Bridges": {
    "TCPListeners": {
      "ingress:8080": {
        "name": "ingress:8080",
        "port": "8080",
        "address": "orders:8080",
        "siteID": "site-a"
      }
    },
    "TCPConnectors": {}
  }
}
```

Map keys are the entity name for `Listeners`, `Connectors` and `SslProfiles`, the module for `LogConfig`, and the prefix for `Addresses`. `Bridges.TCPListeners` and `Bridges.TCPConnectors` are maps of TCP endpoints.

## skrouterd file

`skrouterd -c` loads a JSON array of `[type, body]` pairs. Kubernetes mode reads the same shape from the mounted file.

```json
[
  ["router", { "id": "edge-1", "mode": "edge", "helloMaxAgeSeconds": "3" }],
  ["sslProfile", { "name": "skupper-internal", "caCertFile": "/etc/skupper-router-certs/skupper-internal/ca.crt", "certFile": "/etc/skupper-router-certs/skupper-internal/tls.crt", "privateKeyFile": "/etc/skupper-router-certs/skupper-internal/tls.key" }],
  ["listener", { "name": "amqp", "host": "0.0.0.0", "port": 5672, "role": "normal" }],
  ["tcpListener", { "name": "ingress:8080", "port": "8080", "address": "orders:8080", "siteID": "site-a" }],
  ["log", { "module": "DEFAULT", "enable": "info+" }],
  ["site", { "name": "site-a", "platform": "pot" }]
]
```

When the wrapper writes the file, the entity types come in a fixed order: `router`, `sslProfile`, `listener`, `connector`, `tcpListener`, `tcpConnector`, `address`, `log`, then `site`. Within one type, the order of entries can change from one write to the next.

## Entity types

The wrapper writes and reads these type strings.

| Type string | Field in `router.Config` | Keyed by |
| --- | --- | --- |
| `router` | `Metadata` | One entry |
| `sslProfile` | `SslProfiles` | `name` |
| `listener` | `Listeners` | `name` |
| `connector` | `Connectors` | `name` |
| `tcpListener` | `Bridges.TCPListeners` | `name` |
| `tcpConnector` | `Bridges.TCPConnectors` | `name` |
| `address` | `Addresses` | `prefix` |
| `log` | `LogConfig` | `module` |
| `site` | `SiteConfig` | One entry, written only when present |

When the wrapper reads a file, it skips unknown type strings. A top-level object instead of an array, or a pair that isn't a two-element array, is a parse error.

## Who writes the file

| Mode | Writes `QDROUTERD_CONF` | Reads it |
| --- | --- | --- |
| Edgelet | The wrapper, from the Edgelet object, at startup, after a bridge update and after a certificate scan | `skrouterd`, once at start |
| Kubernetes | The operator, through a mounted ConfigMap. The wrapper never writes it. | The wrapper at startup and on file events, and `skrouterd` once at start |

`skrouterd` doesn't watch the file. A later write changes nothing in the running router until the next start. [Router hot reload](hot-reload.md) describes what the wrapper changes in the running router instead.
