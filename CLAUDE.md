# Router

A Go wrapper image around skupper-router for Eclipse ioFog and Datasance PoT. The wrapper supervises the embedded `skrouterd`, watches its config and hot-reloads it over AMQP. The module path is `github.com/eclipse-iofog/router` on both mirrors; the two differ only by CI variables (registry, OCI labels).

## Layout

```
main.go          entry point
internal/        config, exec, messaging, qdr, resources, router, routerutil, watch
Dockerfile       production image (skupper-router built from a pinned upstream tag)
Dockerfile.dev   local overlay on the upstream skupper-router image
Dockerfile.edge  edge build
docs/, test/, scripts/, hack/
```

## Build and test

- Go version: the one in `go.mod`.
- Gates before a pull request: `make fmt-check`, `make lint`, `make test`, `make security-code`, `make vulncheck`.
- CI also builds the image and runs a Docker smoke test.

## Rules

- Branch from `develop` (feature branches `router/<plan>-<slug>`); pull requests target `develop`.
- Wrapper version and embedded skupper-router version are separate. Record both in `CHANGELOG.md` and the README table when either changes.
- Base images and the upstream skupper-router tag are pinned. Change them deliberately and say so in the changelog.
- After changing `go.mod`, `go.sum` or a pinned upstream component (skupper-router, qpid-proton, libwebsockets, libunwind), update `sbom.json` if needed, run `make sbom` and commit the four SBOM files; CI runs `make sbom-check`.
- Edgelet marks the router container with the label `edgelet.iofog.org/role=router`. The old `iofog-router` label is gone; don't document it as a contract. The operator's ConfigMap `iofog-router` and certificate name `iofog-router` are separate names and still in use.
- Don't reintroduce per-file copyright headers, `push.yaml`, CI pushes on every branch, `secrets.PAT` for routine CI, or `router-adaptor` publish paths.
- No product-specific names in Go code; the flavour comes from CI variables.
- User-facing changes get a `CHANGELOG.md` entry under `[Unreleased]`.

## Security

Report vulnerabilities through the Eclipse Foundation process. Never commit certificates, keys or credentials.
