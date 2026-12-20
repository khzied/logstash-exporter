package collector

import "github.com/prometheus/client_golang/prometheus"

const (
	counter = prometheus.CounterValue
	gauge   = prometheus.GaugeValue
)

func desc(name, help string, labels ...string) *prometheus.Desc {
	return prometheus.NewDesc(name, help, labels, nil)
}

var (
	pluginLabels = []string{"pipeline", "plugin", "plugin_id", "plugin_type"}

	upDesc = desc("logstash_up", "Whether the last scrape could read Logstash (1) or not (0).")

	// Names, types, labels and help strings below are those of
	// BonnierNews/logstash_exporter, quirks included (counters typed as gauges
	// and the reverse, help texts that repeat the name): changing them breaks
	// existing queries.
	infoNodeDesc = desc("logstash_info_node", "A metric with a constant '1' value labeled by Logstash version.", "version")
	infoOSDesc   = desc("logstash_info_os", "A metric with a constant '1' value labeled by name, arch, version and available_processors to the OS running Logstash.",
		"name", "arch", "version", "available_processors")
	infoJVMDesc = desc("logstash_info_jvm", "A metric with a constant '1' value labeled by name, version and vendor of the JVM running Logstash.",
		"name", "version", "vendor")

	jvmThreadsCountDesc     = desc("logstash_node_jvm_threads_count", "jvm_threads_count")
	jvmThreadsPeakCountDesc = desc("logstash_node_jvm_threads_peak_count", "jvm_threads_peak_count")

	memHeapUsedDesc         = desc("logstash_node_mem_heap_used_bytes", "mem_heap_used_bytes")
	memHeapCommittedDesc    = desc("logstash_node_mem_heap_committed_bytes", "mem_heap_committed_bytes")
	memHeapMaxDesc          = desc("logstash_node_mem_heap_max_bytes", "mem_heap_max_bytes")
	memNonHeapUsedDesc      = desc("logstash_node_mem_nonheap_used_bytes", "mem_nonheap_used_bytes")
	memNonHeapCommittedDesc = desc("logstash_node_mem_nonheap_committed_bytes", "mem_nonheap_committed_bytes")

	memPoolPeakUsedDesc  = desc("logstash_node_mem_pool_peak_used_bytes", "mem_pool_peak_used_bytes", "pool")
	memPoolUsedDesc      = desc("logstash_node_mem_pool_used_bytes", "mem_pool_used_bytes", "pool")
	memPoolPeakMaxDesc   = desc("logstash_node_mem_pool_peak_max_bytes", "mem_pool_peak_max_bytes", "pool")
	memPoolMaxDesc       = desc("logstash_node_mem_pool_max_bytes", "mem_pool_max_bytes", "pool")
	memPoolCommittedDesc = desc("logstash_node_mem_pool_committed_bytes", "mem_pool_committed_bytes", "pool")

	gcDurationDesc = desc("logstash_node_gc_collection_duration_seconds_total", "gc_collection_duration_seconds_total", "collector")
	gcCountDesc    = desc("logstash_node_gc_collection_total", "gc_collection_total", "collector")

	processOpenFDsDesc   = desc("logstash_node_process_open_filedescriptors", "process_open_filedescriptors")
	processMaxFDsDesc    = desc("logstash_node_process_max_filedescriptors", "process_max_filedescriptors")
	processVirtualMemDsc = desc("logstash_node_process_mem_total_virtual_bytes", "process_mem_total_virtual_bytes")
	processCPUDesc       = desc("logstash_node_process_cpu_total_seconds_total", "process_cpu_total_seconds_total")

	pipelineDurationDesc       = desc("logstash_node_pipeline_duration_seconds_total", "pipeline_duration_seconds_total", "pipeline")
	pipelineEventsInDesc       = desc("logstash_node_pipeline_events_in_total", "pipeline_events_in_total", "pipeline")
	pipelineEventsFilteredDesc = desc("logstash_node_pipeline_events_filtered_total", "pipeline_events_filtered_total", "pipeline")
	pipelineEventsOutDesc      = desc("logstash_node_pipeline_events_out_total", "pipeline_events_out_total", "pipeline")

	pluginDurationDesc  = desc("logstash_node_plugin_duration_seconds_total", "plugin_duration_seconds", pluginLabels...)
	pluginEventsInDesc  = desc("logstash_node_plugin_events_in_total", "plugin_events_in", pluginLabels...)
	pluginEventsOutDesc = desc("logstash_node_plugin_events_out_total", "plugin_events_out", pluginLabels...)
	pluginMatchesDesc   = desc("logstash_node_plugin_matches_total", "plugin_matches", pluginLabels...)
	pluginFailuresDesc  = desc("logstash_node_plugin_failures_total", "plugin_failures", pluginLabels...)

	queueEventsDesc          = desc("logstash_node_queue_events", "queue_events", "pipeline")
	queuePageCapacityDesc    = desc("logstash_node_queue_page_capacity_bytes", "queue_page_capacity_bytes", "pipeline")
	queueMaxSizeDesc         = desc("logstash_node_queue_max_size_bytes", "queue_max_size_bytes", "pipeline")
	queueMaxUnreadEventsDesc = desc("logstash_node_queue_max_unread_events", "queue_max_unread_events", "pipeline")

	dlqSizeDesc = desc("logstash_node_dead_letter_queue_size_bytes", "dead_letter_queue_size_bytes", "pipeline")

	// Not in BonnierNews/logstash_exporter.
	queuePushDurationDesc = desc("logstash_node_pipeline_queue_push_duration_seconds_total",
		"Time inputs spent pushing events into the queue. It grows fast when the queue is full.", "pipeline")
	reloadsDesc = desc("logstash_node_pipeline_reloads_total",
		"Pipeline loads and reloads, by result. A pipeline that fails to start counts one failure.", "pipeline", "result")
	flowDesc = desc("logstash_node_pipeline_flow",
		"Current value of a Logstash flow metric (Logstash 8.5 and later), such as worker_utilization or queue_backpressure.", "pipeline", "flow")
	queueSizeDesc = desc("logstash_node_queue_size_bytes",
		"Size on disk of the persisted queue. Compare it with logstash_node_queue_max_size_bytes.", "pipeline")
	dlqMaxSizeDesc = desc("logstash_node_dead_letter_queue_max_size_bytes",
		"Maximum size of the dead letter queue.", "pipeline")
	dlqDroppedDesc = desc("logstash_node_dead_letter_queue_dropped_events_total",
		"Events that could not be written to the full dead letter queue, and are lost.", "pipeline")
	dlqExpiredDesc = desc("logstash_node_dead_letter_queue_expired_events_total",
		"Events removed from the dead letter queue because they were older than its retention.", "pipeline")
	documentsDesc = desc("logstash_node_plugin_documents_total",
		"Documents handled by an elasticsearch output, by result: successes, non_retryable_failures, dlq_routed.",
		append(pluginLabels[:4:4], "result")...)
	bulkRequestsDesc = desc("logstash_node_plugin_bulk_requests_total",
		"Bulk requests sent by an elasticsearch output, by result: successes, with_errors (some documents refused), failures (whole request failed).",
		append(pluginLabels[:4:4], "result")...)
	bulkResponsesDesc = desc("logstash_node_plugin_bulk_responses_total",
		"Bulk requests sent by an elasticsearch output, by HTTP status of the reply. 429 means Elasticsearch is overloaded.",
		append(pluginLabels[:4:4], "code")...)
)

// allDescs lists every metric of the collector, for Describe.
var allDescs = []*prometheus.Desc{
	upDesc, infoNodeDesc, infoOSDesc, infoJVMDesc,
	jvmThreadsCountDesc, jvmThreadsPeakCountDesc,
	memHeapUsedDesc, memHeapCommittedDesc, memHeapMaxDesc, memNonHeapUsedDesc, memNonHeapCommittedDesc,
	memPoolPeakUsedDesc, memPoolUsedDesc, memPoolPeakMaxDesc, memPoolMaxDesc, memPoolCommittedDesc,
	gcDurationDesc, gcCountDesc,
	processOpenFDsDesc, processMaxFDsDesc, processVirtualMemDsc, processCPUDesc,
	pipelineDurationDesc, pipelineEventsInDesc, pipelineEventsFilteredDesc, pipelineEventsOutDesc,
	pluginDurationDesc, pluginEventsInDesc, pluginEventsOutDesc, pluginMatchesDesc, pluginFailuresDesc,
	queueEventsDesc, queuePageCapacityDesc, queueMaxSizeDesc, queueMaxUnreadEventsDesc, dlqSizeDesc,
	queuePushDurationDesc, reloadsDesc, flowDesc, queueSizeDesc,
	dlqMaxSizeDesc, dlqDroppedDesc, dlqExpiredDesc, documentsDesc, bulkRequestsDesc, bulkResponsesDesc,
}
