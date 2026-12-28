---
title: Operate the router
description: Change TCP bridges, rotate certificates and change other router settings in Edgelet mode and in Kubernetes mode, and know when a restart is needed.
audience: operator
---

# Operate the router

This page lists the steps for common changes to a running router, in Edgelet mode and in Kubernetes mode. For the reasons behind each step, see [Router hot reload](hot-reload.md).

## What needs a restart

| Change | Edgelet mode | Kubernetes mode |
| --- | --- | --- |
| Add, remove or change a connector, TCP listener or TCP connector | Live | Live |
| New certificate files for an SSL profile the router has | Live | Live |
| `sslProfile` on a TCP listener or connector, and nothing else | Restart | Restart |
| Router ID, mode, AMQP listeners, addresses, log modules or site | Restart | Restart |
| A new SSL profile for a connector | Live | Live |
| Any other new SSL profile | Restart | Restart |

## Edgelet mode

### Start the router

1. Leave `SKUPPER_PLATFORM` unset, or set it to `pot` or `iofog`.
2. Set `EDGELET_MICROSERVICE_UID` to the microservice's ID.
3. Mount the service-account token and CA. Keep `SSL=true` unless Edgelet serves plain HTTP on port `54321`.
4. Put the router definition in the microservice configuration as the object shape, not the `skrouterd` array. See [Router configuration formats](config-format.md). Include every listener, connector, address and SSL profile the router needs at start.
5. Start the container. The wrapper starts `skrouterd` only after the first `GET /v1/microservices/config` succeeds.

### Change a connector, TCP listener or TCP connector

1. Update the microservice configuration in the control plane. Edgelet sends a control signal to the wrapper.
2. Check the result in the router log (`CREATE` and `DELETE` lines), or query the router's management interface.

No restart is needed.

### Rotate a certificate

Replace `ca.crt`, `tls.crt` or `tls.key` in the profile's folder under `SSL_PROFILE_PATH`. About 500 milliseconds later, the wrapper sends `UPDATE` on that profile.

### Change anything else

Update the microservice configuration, then restart the container. At start the wrapper fetches the configuration, writes a new file and starts a new `skrouterd`.

## Kubernetes mode

### Start the router

1. Set `SKUPPER_PLATFORM=kubernetes`. `EDGELET_MICROSERVICE_UID` isn't used.
2. Mount the `skrouterd` array file at `/tmp/skrouterd.json`. If you set `QDROUTERD_CONF`, keep it at `/tmp/skrouterd.json`, because `launch.sh` opens only that path.
3. Make sure the file exists within about 30 seconds of the start and parses as the array.

### Change a connector, TCP listener or TCP connector

Update the mounted file. After 500 milliseconds without further events, the wrapper compares the connectors and bridges and applies the difference. A rewrite with identical content does nothing.

<!-- TODO(verify): confirm that a ConfigMap update produces a Create or Write event on the exact file path. See the note in hot-reload.md. -->

### Rotate a certificate

Replace the files under `SSL_PROFILE_PATH`, as in Edgelet mode. The wrapper doesn't change the mounted configuration file.

### Change anything else

Update the file, then restart the pod. The running router keeps the AMQP listeners it loaded at start.
