# Changelog

Each release needs a section here: its text opens the GitHub release notes, and
a release without one fails before anything is published. Versions follow
[semantic versioning](https://semver.org).

## [Unreleased]

### Added

- A security policy, `SECURITY.md`, with private vulnerability reporting.
- Dependabot updates for the Go modules, the GitHub Actions and the base images.

### Changed

- The base images are pinned by digest, so two builds of the same commit are
  identical.
- Releases are started from the Release workflow, which creates the version
  tag itself. Tags are no longer pushed by hand.
- The Docker Hub workflow reads its token from the `dockerhub` environment,
  which only `main` can use.

## [1.0.0] - 2026-12-20

First release: a replacement for the archived
[BonnierNews/logstash_exporter](https://github.com/BonnierNews/logstash_exporter).

### Added

- The same metric names, types, labels, flags and port as BonnierNews' exporter.
- `logstash_up`, pipeline reloads, time inputs wait for a full queue, flow
  metrics, persisted queue size, dead letter queue details, and the documents
  and bulk requests of the Elasticsearch output, including HTTP 429.
- Support for Logstash 8.0 to 8.19 and 9.0 to 9.6.
- A non-root image for amd64 and arm64, with an SBOM, build provenance and the
  licences of everything built in.
- Alert rules and monitoring advice in [MONITORING.md](https://github.com/khzied/logstash-exporter/blob/main/MONITORING.md).
- GitHub releases with the changelog, contributors, image details and SBOM
  files, and manual publishing to Docker Hub.

### Changed from BonnierNews' exporter

- Wrong values are fixed: memory pool peaks, GC time unit, durations rounded
  to whole seconds.
- Values that Logstash does not report are left out, not exported as 0.
- Logstash 5 and 6 are not supported.
