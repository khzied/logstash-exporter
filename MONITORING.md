# Monitoring Logstash: which metrics to use

Recommendations for the metrics exposed by logstash-exporter. The full metric
list is in the [README](README.md#metrics). Everything below was checked
against a real Logstash 8.19 sending to an Elasticsearch that accepted,
refused (HTTP 429) and rejected (HTTP 400) events.

## Start here

| Question | Metric | Healthy |
|---|---|---|
| Is Logstash running? | `logstash_up` | 1 |
| Are all pipelines running? | `logstash_node_pipeline_reloads_total{result="failure"}`, and `logstash_node_pipeline_events_in_total` present for each pipeline | flat; present |
| Are events delivered? | `logstash_node_plugin_documents_total{result="successes"}` (Elasticsearch output), else `logstash_node_pipeline_events_out_total` | rising when there are logs |
| Are events lost? | `logstash_node_plugin_documents_total{result="non_retryable_failures"}`, `{result="dlq_routed"}` without a dead letter queue, `logstash_node_dead_letter_queue_dropped_events_total` | flat |
| Are events set aside? | `logstash_node_plugin_documents_total{result="dlq_routed"}`, `logstash_node_dead_letter_queue_size_bytes` | flat |
| Are inputs blocked? | `rate(logstash_node_pipeline_queue_push_duration_seconds_total[5m])`, or `logstash_node_pipeline_flow{flow="queue_backpressure"}` on Logstash 8.5 and later | near 0 |
| Is the disk queue filling up? | `logstash_node_queue_size_bytes / logstash_node_queue_max_size_bytes` | well below 0.8 |
| Is Elasticsearch overloaded? | `logstash_node_plugin_bulk_responses_total{code="429"}` | flat |
| Is Logstash short of workers or memory? | `logstash_node_pipeline_flow{flow="worker_utilization"}` (Logstash 8.13 and later), `logstash_node_mem_heap_used_bytes / logstash_node_mem_heap_max_bytes` | below 80, below 0.9 |

## Life of an event

```
input -> queue -> filters -> outputs
  |        |         |          '-> Elasticsearch: successes          delivered
  |        |         |              dlq_routed  -> dead letter queue   set aside (lost if the pipeline has none)
  |        |         |              non_retryable_failures             lost
  |        |         |              429, 5xx, no connection            retried until it works, stays in the queue
  |        |         '-> drop filter                                   removed on purpose
  |        '-> memory: lost if Logstash stops; persisted: kept on disk
  '-> when the queue is full the input waits: queue_push_duration grows
```

| Stage | Series | Meaning |
|---|---|---|
| Input | `logstash_node_plugin_events_out_total{plugin_type="input"}` | Read by this input |
| | `logstash_node_pipeline_queue_push_duration_seconds_total` | Time inputs waited for room in the queue |
| Pipeline | `logstash_node_pipeline_events_in_total` | Accepted into the queue |
| | `logstash_node_pipeline_events_filtered_total` | Taken from the queue by the workers and passed through the filters |
| | `logstash_node_pipeline_events_out_total` | Left the outputs, **including events the output rejected** |
| Filter | `logstash_node_plugin_events_in_total` minus `..._out_total`, for `plugin="drop"` | Removed on purpose |
| | `logstash_node_plugin_failures_total` | Lines grok could not parse: kept, tagged `_grokparsefailure` |
| Queue | `in - filtered` | Retained: waiting in the queue |
| | `logstash_node_queue_size_bytes` | Persisted queue only: bytes on disk |
| Elasticsearch output | `logstash_node_plugin_documents_total{result="successes"}` | Delivered and confirmed |
| | `...{result="dlq_routed"}` | Rejected (for example a mapping error), sent to the dead letter queue |
| | `...{result="non_retryable_failures"}` | Rejected, and lost |
| | `logstash_node_plugin_bulk_responses_total{code="429"}` | Elasticsearch asked to slow down; the batch is retried |
| | `logstash_node_plugin_bulk_requests_total{result="failures"}` | A whole request failed (429, 5xx, no connection); retried |

Two traps, both seen in tests:

- **Rejected events count as out.** `pipeline_events_out_total` and the output's
  `events_out` include events that Elasticsearch rejected. Use the `documents`
  series to know what was delivered.
- **`dlq_routed` counts even when the dead letter queue is off.** Logstash then
  logs "Could not index event" and the event is gone. A pipeline has a dead
  letter queue when `logstash_node_dead_letter_queue_size_bytes` exists for it.

Only the Elasticsearch output reports `documents` and `bulk_*`. For other
outputs, compare `pipeline_events_out_total` with what the destination received.

## Alert rules

Thresholds and durations are starting points: adjust them to your traffic.
Replace `job="logstash"` with the name of your scrape job.

```yaml
groups:
  - name: logstash
    rules:
      - alert: LogstashExporterDown
        expr: up{job="logstash"} == 0
        for: 5m
        labels: {severity: warning}
        annotations:
          summary: "No metrics from {{ $labels.instance }}: the state of Logstash is unknown"

      - alert: LogstashDown
        expr: logstash_up == 0
        for: 2m
        labels: {severity: critical}
        annotations:
          summary: "Logstash is not answering on {{ $labels.instance }}"

      - alert: LogstashPipelineNotRunning
        expr: |
          logstash_node_pipeline_reloads_total{result="failure"} > 0
            unless on(job, instance, pipeline) logstash_node_pipeline_events_in_total
        for: 2m
        labels: {severity: critical}
        annotations:
          summary: "Pipeline {{ $labels.pipeline }} on {{ $labels.instance }} failed to start"

      - alert: LogstashPipelineReloadFailed
        expr: increase(logstash_node_pipeline_reloads_total{result="failure"}[15m]) > 0
        labels: {severity: warning}
        annotations:
          summary: "A new configuration of pipeline {{ $labels.pipeline }} on {{ $labels.instance }} was refused"

      - alert: LogstashEventsLost
        expr: |
          increase(logstash_node_plugin_documents_total{result="non_retryable_failures"}[5m]) > 0
          or (increase(logstash_node_plugin_documents_total{result="dlq_routed"}[5m]) > 0
                unless on(job, instance, pipeline) logstash_node_dead_letter_queue_size_bytes)
          or increase(logstash_node_dead_letter_queue_dropped_events_total[5m]) > 0
        labels: {severity: critical}
        annotations:
          summary: "Pipeline {{ $labels.pipeline }} on {{ $labels.instance }} is losing events"

      - alert: LogstashDeadLetters
        expr: |
          increase(logstash_node_plugin_documents_total{result="dlq_routed"}[5m]) > 0
            and on(job, instance, pipeline) logstash_node_dead_letter_queue_size_bytes
        labels: {severity: warning}
        annotations:
          summary: "Pipeline {{ $labels.pipeline }} on {{ $labels.instance }} sends events to its dead letter queue"

      - alert: LogstashInputsBlocked
        expr: rate(logstash_node_pipeline_queue_push_duration_seconds_total[5m]) > 0.5
        for: 10m
        labels: {severity: warning}
        annotations:
          summary: "Inputs of pipeline {{ $labels.pipeline }} on {{ $labels.instance }} wait for room in a full queue"

      - alert: LogstashPersistedQueueNearlyFull
        expr: logstash_node_queue_size_bytes / logstash_node_queue_max_size_bytes > 0.8
        for: 5m
        labels: {severity: warning}
        annotations:
          summary: "Persisted queue of {{ $labels.pipeline }} on {{ $labels.instance }} is {{ $value | humanizePercentage }} full"

      - alert: LogstashOutputOverloaded
        expr: increase(logstash_node_plugin_bulk_responses_total{code="429"}[5m]) > 0
        for: 5m
        labels: {severity: warning}
        annotations:
          summary: "Elasticsearch refuses events from {{ $labels.instance }} (HTTP 429)"

      - alert: LogstashOutputFailing
        expr: increase(logstash_node_plugin_bulk_requests_total{result="failures"}[5m]) > 0
        for: 15m
        labels: {severity: warning}
        annotations:
          summary: "Output {{ $labels.plugin_id }} of {{ $labels.pipeline }} on {{ $labels.instance }} keeps retrying"

      - alert: LogstashHeapHigh
        expr: logstash_node_mem_heap_used_bytes / logstash_node_mem_heap_max_bytes > 0.9
        for: 15m
        labels: {severity: warning}
        annotations:
          summary: "Logstash on {{ $labels.instance }} uses {{ $value | humanizePercentage }} of its heap"
```

## Dashboard queries

```promql
# read and delivered, per second: the two lines should stay together
sum by (instance, pipeline) (rate(logstash_node_pipeline_events_in_total[5m]))
sum by (instance, pipeline) (rate(logstash_node_plugin_documents_total{result="successes"}[5m]))

# retained events in the queue, and how full the persisted queue is
logstash_node_pipeline_events_in_total - logstash_node_pipeline_events_filtered_total
logstash_node_queue_size_bytes / logstash_node_queue_max_size_bytes

# share of time inputs were blocked, and how busy the workers are (100 = all busy)
rate(logstash_node_pipeline_queue_push_duration_seconds_total[5m])
logstash_node_pipeline_flow{flow="worker_utilization"}

# slowest plugins: milliseconds per event
1000 * rate(logstash_node_plugin_duration_seconds_total[5m]) / rate(logstash_node_plugin_events_out_total[5m])

# what happened to documents sent to Elasticsearch
sum by (instance, pipeline, result) (rate(logstash_node_plugin_documents_total[5m]))
```

## Not worth alerting on

- `logstash_node_pipeline_flow` other than `worker_utilization` and
  `queue_backpressure`: throughputs are easier to read as `rate()` of the counters.
- `logstash_node_mem_pool_*`, `logstash_node_gc_*`: for investigating, not alerting;
  heap usage above covers memory pressure.
- `logstash_node_queue_events`, `logstash_node_queue_max_unread_events`: Logstash
  reports 0 for both on recent versions.
