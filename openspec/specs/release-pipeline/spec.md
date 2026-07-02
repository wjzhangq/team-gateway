# release-pipeline Specification

## Purpose
TBD - created by archiving change release-binaries-workflow. Update Purpose after archive.
## Requirements
### Requirement: Tag-triggered release build

The release workflow SHALL trigger on push of a git tag matching `v*` and build release artifacts for all supported platforms.

#### Scenario: Push a version tag

- **WHEN** a git tag matching `v*` (e.g. `v1.0.0`) is pushed to the repository
- **THEN** the GitHub Actions release workflow starts and builds artifacts for every platform in the support matrix

#### Scenario: Push a non-version branch or tag

- **WHEN** a commit or a tag not matching `v*` is pushed
- **THEN** the release workflow does not run

### Requirement: Cross-platform artifact matrix

The workflow SHALL produce artifacts for `linux/amd64`, `linux/arm64`, and `darwin/arm64`, cross-compiled with `CGO_ENABLED=0` on a Linux runner without requiring a macOS runner.

#### Scenario: All target platforms are built

- **WHEN** the release workflow runs to completion
- **THEN** exactly three platform artifacts are produced, one each for `linux/amd64`, `linux/arm64`, and `darwin/arm64`

#### Scenario: Cross-compilation without native runners

- **WHEN** building the `darwin/arm64` artifact
- **THEN** the build runs on a Linux runner using `GOOS`/`GOARCH` environment variables and does not require a macOS runner

### Requirement: Bundle caddy and control-plane together

Each platform artifact SHALL contain both the control-plane binary (built with `go build`) and a custom caddy binary (built with xcaddy, no DNS provider modules), packaged as a single `team-gateway_<os>_<arch>.tar.gz`.

#### Scenario: Artifact contains both binaries

- **WHEN** a platform artifact `team-gateway_<os>_<arch>.tar.gz` is extracted
- **THEN** it contains both the `control-plane` binary and the `caddy` binary for that platform

#### Scenario: Caddy built without DNS provider

- **WHEN** the caddy binary is built for a release
- **THEN** it is built with an empty `DNS_PROVIDER` (on-demand TLS only, no wildcard DNS-01 modules), matching the empty-provider branch of `build/build-caddy.sh`

### Requirement: Checksums for artifacts

The workflow SHALL generate a `checksums.txt` file containing SHA-256 checksums of every platform artifact.

#### Scenario: Checksums cover all artifacts

- **WHEN** the release is published
- **THEN** a `checksums.txt` file is included that lists a SHA-256 hash for each `team-gateway_<os>_<arch>.tar.gz`

### Requirement: Publish GitHub Release

The workflow SHALL create a GitHub Release for the pushed tag and upload all platform artifacts and the checksums file to it.

#### Scenario: Release created with all assets

- **WHEN** the release workflow completes successfully
- **THEN** a GitHub Release exists for the tag with all three platform tar.gz files and `checksums.txt` attached as assets

#### Scenario: Release fails if a build fails

- **WHEN** any platform build fails
- **THEN** the workflow fails and no partial Release is published with missing platform artifacts

