---
title: Router reference
description: Reference for the Router image, the skupper-router wrapper that carries service traffic between Edgelet nodes and the control plane.
audience: operator
---

# Router reference

The Router image runs skupper-router (`skrouterd`) for a fleet of Edgelet nodes and for the control plane. These pages describe how the wrapper process starts the router, where its configuration comes from and which changes it applies while the router runs. They are for operators who run the image and for contributors who work on the wrapper.

The wrapper is a Go process that is the container's main process. It doesn't route traffic itself. It writes or reads the `skrouterd` configuration file, starts `skrouterd` as a child process, and applies later changes through the router's AMQP management interface on `localhost:5672`.

## Two modes

The `SKUPPER_PLATFORM` environment variable selects one of two modes.

| Mode | Where it runs | Configuration source |
| --- | --- | --- |
| Edgelet | As a system microservice on an Edgelet node | The Edgelet local API (`GET /v1/microservices/config`) |
| Kubernetes | In the router Deployment that the Kubernetes operator creates | A file the operator mounts at `QDROUTERD_CONF` |

In both modes the wrapper changes connectors, TCP listeners and TCP connectors in the running router, and reloads certificates for SSL profiles the router already has. Every other change takes effect when the container restarts. [Hot reload](hot-reload.md) explains why.

## Pages

- [Router configuration](configuration.md): the environment variables, paths and Edgelet connection settings.
- [Router configuration formats](config-format.md): the Edgelet configuration object and the `skrouterd` file.
- [Router hot reload](hot-reload.md): startup in each mode, what a configuration change does and how the process exits.
- [Router certificates](certificates.md): SSL profile directories and certificate rotation.
- [Operate the router](operations.md): how to change bridges, rotate certificates and change everything else.

## Versions

The image version follows the platform release, for example `{{PLATFORM_TRAIN}}`. The embedded skupper-router has its own version, which `CHANGELOG.md` records for each image release. The [release notes](https://docs.datasance.com/release-notes/whats-new) list the versions that ship together.

The image runs as user ID `10000` on `linux/amd64`, `linux/arm64`, `linux/arm/v7` and `linux/riscv64`.
