# logstash-exporter

Prometheus exporter for Logstash. It replaces the archived
[BonnierNews/logstash_exporter](https://github.com/BonnierNews/logstash_exporter):
same metric names, types, labels, flags and port (9198), plus metrics for
pipeline health, queues, dead letters and the Elasticsearch output.

Compatible with [Logstash 8.0 to 8.19 and 9.0 to 9.6](#compatible-logstash-versions).

## Use

Logstash serves its monitoring API on port 9600. Make it reachable from the
exporter in `logstash.yml`:

```yaml
api.http.host: 0.0.0.0   # or keep 127.0.0.1 and run the exporter next to Logstash
api.http.port: 9600
```

```
make docker VERSION=1.0.0
docker run --rm --network host logstash-exporter:1.0.0 -logstash.endpoint http://localhost:9600
curl localhost:9198/metrics
```

| Flag | Default | |
|---|---|---|
| `-logstash.endpoint` | `http://localhost:9600` | `http://` or `https://`. With `api.auth.type: basic`, put the user and password in the URL: `http://user:password@host:9600` |
| `-logstash.timeout` | `10s` | For a whole scrape. Keep it below Prometheus' `scrape_timeout`, or a hung Logstash shows as a failed scrape instead of `logstash_up 0` |
| `-web.listen-address` | `:9198` | |
| `-web.telemetry-path` | `/metrics` | |
| `-tls.certfile`, `-tls.keyfile` | | Serve https; set both |
| `-log.level` | `info` | `debug`, `info`, `warn`, `error` |
| `-log.format` | `json` | `json` or `logfmt` |
| `-version` | | |

Flags also work with two dashes, as in BonnierNews' exporter: `--logstash.endpoint`.

A password in the URL is visible in the process list. On Kubernetes, put the
whole URL in a Secret and pass it with `-logstash.endpoint=$(LOGSTASH_URL)`.
The exporter never logs the password.

For a liveness probe use `/`, which does not query Logstash.

## Compatible Logstash versions

The latest patch of every minor release was tested in a container: two
pipelines (memory queue, and persisted queue with dead letter queue), 300
events, stop, restart.

| Logstash | Tested | Limits |
|---|---|---|
| 8.0 – 8.2 | 8.0.1, 8.1.3, 8.2.3 | No flow metrics. Dead letter queue: size only |
| 8.3 | 8.3.3 | No flow metrics. No expired dead letter count |
| 8.4 | 8.4.3 | No flow metrics |
| 8.5 – 8.12 | 8.5.3, 8.6.2, 8.7.1, 8.8.2, 8.9.2, 8.10.4, 8.11.4, 8.12.2 | No `worker_utilization` flow |
| 8.13 – 8.19 | 8.13.4, 8.14.3, 8.15.5, 8.16.6, 8.17.10, 8.18.8, 8.19.26 | None |
| 9.0 – 9.6 | 9.0.8, 9.1.10, 9.2.8, 9.3.8, 9.4.10, 9.5.8, 9.6.0 | None |

Flow metrics appear a few seconds after a pipeline starts.

The limits come from Logstash, which does not report these values.

Logstash 7.17 is not covered by these tests: only stats captured from 7.17.29
are checked, in the unit tests.

## Metrics

From BonnierNews' exporter:

| Metric | Labels |
|---|---|
| `logstash_info_node`, `logstash_info_os`, `logstash_info_jvm` | version and platform, value 1 |
| `logstash_node_jvm_threads_count`, `logstash_node_jvm_threads_peak_count` | |
| `logstash_node_mem_heap_{used,committed,max}_bytes`, `logstash_node_mem_nonheap_{used,committed}_bytes` | |
| `logstash_node_mem_pool_{used,peak_used,max,peak_max,committed}_bytes` | `pool`: old, young, survivor |
| `logstash_node_gc_collection_duration_seconds_total`, `logstash_node_gc_collection_total` | `collector`: old, young |
| `logstash_node_process_{open,max}_filedescriptors`, `logstash_node_process_mem_total_virtual_bytes`, `logstash_node_process_cpu_total_seconds_total` | |
| `logstash_node_pipeline_events_{in,filtered,out}_total`, `logstash_node_pipeline_duration_seconds_total` | `pipeline` |
| `logstash_node_plugin_events_{in,out}_total`, `logstash_node_plugin_duration_seconds_total` | `pipeline`, `plugin`, `plugin_id`, `plugin_type` |
| `logstash_node_plugin_matches_total`, `logstash_node_plugin_failures_total` | same; grok and other filters that count matches |
| `logstash_node_queue_events`, `logstash_node_queue_page_capacity_bytes`, `logstash_node_queue_max_size_bytes`, `logstash_node_queue_max_unread_events` | `pipeline`; persisted queues only |
| `logstash_node_dead_letter_queue_size_bytes` | `pipeline`; pipelines with a dead letter queue |
| `logstash_exporter_scrape_duration_seconds` | `collector`: info, node; `result`: success, error |
| `logstash_exporter_build_info` | |

Not in BonnierNews' exporter:

| Metric | |
|---|---|
| `logstash_up` | 1 if Logstash answered the last scrape |
| `logstash_node_pipeline_queue_push_duration_seconds_total` | Time inputs waited for room in the queue: it grows when the queue is full |
| `logstash_node_pipeline_reloads_total` | `result`: success, failure. A pipeline that fails to start counts one failure |
| `logstash_node_pipeline_flow` | `flow`: current value of each Logstash flow metric, such as `worker_utilization` (0 to 100) and `queue_backpressure` |
| `logstash_node_queue_size_bytes` | Persisted queue size on disk; compare with `logstash_node_queue_max_size_bytes` |
| `logstash_node_dead_letter_queue_max_size_bytes`, `..._dropped_events_total`, `..._expired_events_total` | Dead letter queue capacity, events lost because it was full, events removed by its retention |
| `logstash_node_plugin_documents_total` | Elasticsearch output; `result`: successes, dlq_routed, non_retryable_failures |
| `logstash_node_plugin_bulk_requests_total` | Elasticsearch output; `result`: successes, with_errors, failures |
| `logstash_node_plugin_bulk_responses_total` | Elasticsearch output; `code`: HTTP status, such as 429 |

Which ones to watch, the traps (rejected events count as `out`), and
ready-made alert rules: [MONITORING.md](MONITORING.md).

A value that Logstash does not report is left out, not exported as 0.

## Differences from BonnierNews' exporter

- `logstash_up` exists, and is 0 while Logstash is down. BonnierNews' exporter
  then exported nothing and recorded the scrape as a success.
- Values are fixed where BonnierNews' were wrong: the `young` and `survivor`
  pools reported the `old` pool's peak values, GC time was in milliseconds in
  a metric named seconds, and durations were rounded down to whole seconds.
- Series that Logstash does not report are left out instead of exported as 0:
  `events_in` of inputs, `matches` and `failures` of filters other than grok,
  and pipelines that failed to start.
- `logstash_node_dead_letter_queue_size_bytes` is exported for every pipeline
  with a dead letter queue, even when it is empty; BonnierNews skipped 0.
- Filter and output durations are both exported; BonnierNews had filters only.
- `/` serves a short page instead of redirecting to `/metrics`, so a probe on
  `/` does not query Logstash.
- Logstash 5 and 6 are not supported.

## Develop

```
make test         # vet and unit tests with the race detector
make e2e          # the image against a real Logstash container
make docker && docker compose up -d   # demo: Logstash 8.19.13 and the exporter on :9198
make scan-code scan-image   # known vulnerabilities
make compat       # e2e on every compatible Logstash release; long, large downloads
make docker-push IMAGE=registry.example.com/logstash-exporter VERSION=1.0.0   # amd64 + arm64
```

`docker-push` needs a builder that supports several platforms. If yours does
not, create one first: `docker buildx create --use`.

### GitHub Actions

| Workflow | Runs | Does |
|---|---|---|
| CI | push to `main`, pull requests | unit tests, and end-to-end on Logstash 8.19 and 9.6 |
| Release | by hand, with a version | checks the changelog, runs CI, creates the tag `v<version>`, publishes `ghcr.io/khzied/logstash-exporter` for amd64 and arm64 with an SBOM and provenance, and writes the GitHub release page |
| GitHub release page | by Release, or by hand | creates or refreshes the page of one version |
| Publish to Docker Hub | by hand | copies a released image to `docker.io/khzied/logstash-exporter` |
| Security scan | weekly, or by hand | `make scan-code scan-image` |
| Logstash compatibility | by hand | `make compat` |

To release, rename the `Unreleased` section of [CHANGELOG.md](CHANGELOG.md) to
the new version and merge that. Then open Actions, then **Release**, then
**Run workflow** on `main`, and enter the version without the `v`; or run
`gh workflow run release.yml -f version=<version>`. The workflow creates the
tag: never push tags yourself. If a release fails half way, run it again with
the same version.

### Docker Hub

Publishing is always manual, and copies the released image unchanged. In
GitHub, open Actions, then **Publish to Docker Hub**, then **Run workflow**, and
enter the version without the `v`. Run it from `main`: it reads a Docker Hub
access token from the secret `DOCKERHUB_TOKEN` of the environment `dockerhub`,
which only `main` can use. From a terminal:

```
gh workflow run dockerhub.yml -f version=1.0.0
```

or from your machine, logged in to both `ghcr.io` and Docker Hub:

```
make dockerhub VERSION=1.0.0
```

### SBOM

Read the SBOM (SPDX) of a published image:

```
docker buildx imagetools inspect ghcr.io/khzied/logstash-exporter:1.0.0 --format '{{ json .SBOM }}'
```

To copy the image to another registry, use a tool that keeps the whole index,
such as `crane copy`: `docker pull` and `docker push` can drop the SBOM.

## Security

Report a vulnerability privately, as described in [SECURITY.md](SECURITY.md).

## Licence

[MIT](LICENSE). The licences of Go and of the libraries built into the binary
are in `/licenses` in the image. Metric names and help texts follow
[BonnierNews/logstash_exporter](https://github.com/BonnierNews/logstash_exporter), also MIT.
