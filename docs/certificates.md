---
title: Router certificates
description: How the Router wrapper finds SSL profiles under SSL_PROFILE_PATH and reloads rotated certificates in the running skupper-router.
audience: operator
---

# Router certificates

This page describes how the Router wrapper turns certificate folders into SSL profiles and how it reloads a rotated certificate without a restart. The same rules apply in Edgelet mode and in Kubernetes mode.

## Profile directories

`SSL_PROFILE_PATH` (default `/etc/skupper-router-certs`) holds one folder per profile. The folder name is the profile name. A folder counts only when it contains `ca.crt`. `tls.crt` and `tls.key` are optional.

```text
/etc/skupper-router-certs/
  skupper-internal/
    ca.crt
    tls.crt
    tls.key
  orders-tls/
    ca.crt
```

A scan of the `skupper-internal` folder produces this profile. Paths are absolute.

```json
{
  "name": "skupper-internal",
  "caCertFile": "/etc/skupper-router-certs/skupper-internal/ca.crt",
  "certFile": "/etc/skupper-router-certs/skupper-internal/tls.crt",
  "privateKeyFile": "/etc/skupper-router-certs/skupper-internal/tls.key"
}
```

## What the watcher does

The watcher registers the base directory and each folder directly under it. A folder created later is watched too. Folders deeper than one level aren't. `Create`, `Write` and `Remove` events are debounced for 500 milliseconds, then the wrapper scans the tree again.

When the scan finds at least one profile, the wrapper:

1. Copies each profile into its in-memory configuration by name. Profiles that are gone from disk stay in memory.
2. In Edgelet mode, writes `QDROUTERD_CONF` from the in-memory configuration. In Kubernetes mode it doesn't touch the mounted file.
3. Sends an AMQP `UPDATE` on `io.skupper.router.sslProfile` for each scanned profile, with the attributes the router already has, so `skrouterd` reads the certificate files again.

When the scan finds no profile, for example because no folder has a `ca.crt` yet, nothing happens.

If the base directory doesn't exist when the watcher starts, the watcher stops without a log line. It doesn't wait for the directory to appear.

## Rotation and new profiles

Rotation works for profiles that `skrouterd` loaded at start. The `UPDATE` looks the profile up by name and makes the router read its files again.

A new profile folder doesn't create a profile in the running router. The wrapper adds it to memory, and in Edgelet mode to the file, but the `UPDATE` fails with a logged error because the router has no profile of that name. The profile becomes active after a restart with the profile in the initial configuration.

## Source map

| Behaviour | Code |
| --- | --- |
| Directory scan and watch | `internal/watch/ssl.go` |
| Merge into memory, file write, reload | `internal/router/router.go` (`OnSSLProfilesFromDisk`) |
| AMQP `UPDATE` | `internal/qdr/amqp_mgmt.go` (`ReloadSslProfile`) |
