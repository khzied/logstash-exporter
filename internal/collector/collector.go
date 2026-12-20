// Package collector turns Logstash's monitoring API into Prometheus metrics.
package collector

import (
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// Collector queries Logstash on every scrape. Apart from the scrape duration
// summary it keeps no state, so values are never stale.
type Collector struct {
	client    *Client
	log       *slog.Logger
	durations *prometheus.SummaryVec
}

// New returns a Collector.
func New(client *Client, log *slog.Logger) *Collector {
	return &Collector{
		client: client,
		log:    log,
		// Name, help and labels of BonnierNews/logstash_exporter.
		durations: prometheus.NewSummaryVec(prometheus.SummaryOpts{
			Name: "logstash_exporter_scrape_duration_seconds",
			Help: "logstash_exporter: Duration of a scrape job.",
		}, []string{"collector", "result"}),
	}
}

// Describe implements prometheus.Collector.
func (c *Collector) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range allDescs {
		ch <- d
	}
	c.durations.Describe(ch)
}

// Collect implements prometheus.Collector. If Logstash cannot be read, only
// logstash_up 0 and the scrape durations are reported.
func (c *Collector) Collect(ch chan<- prometheus.Metric) {
	defer c.durations.Collect(ch)

	info, stats, err := c.client.fetch(c.observe)
	if err != nil {
		c.log.Error("cannot read logstash stats", "err", err)
		ch <- prometheus.MustNewConstMetric(upDesc, gauge, 0)
		return
	}
	ch <- prometheus.MustNewConstMetric(upDesc, gauge, 1)
	m := emitter{ch}
	m.info(info)
	m.node(stats)
	for _, id := range slices.Sorted(maps.Keys(stats.Pipelines)) {
		m.pipeline(id, stats.Pipelines[id])
	}
}

// observe records the duration of one API call under BonnierNews' collector
// names: "info" for /_node, "node" for /_node/stats.
func (c *Collector) observe(name string, d time.Duration, err error) {
	result := "success"
	if err != nil {
		result = "error"
	}
	c.durations.WithLabelValues(name, result).Observe(d.Seconds())
}

type emitter struct{ ch chan<- prometheus.Metric }

func (e emitter) emit(d *prometheus.Desc, t prometheus.ValueType, v float64, labels ...string) {
	e.ch <- prometheus.MustNewConstMetric(d, t, v, labels...)
}

// optional emits v unless Logstash did not report it.
func (e emitter) optional(d *prometheus.Desc, t prometheus.ValueType, v *float64, labels ...string) {
	if v != nil {
		e.emit(d, t, *v, labels...)
	}
}

func seconds(ms float64) float64 { return ms / 1000 }

func (e emitter) info(i *nodeInfo) {
	e.emit(infoNodeDesc, counter, 1, i.Version)
	e.emit(infoOSDesc, counter, 1, i.OS.Name, i.OS.Arch, i.OS.Version, strconv.Itoa(i.OS.AvailableProcessors))
	e.emit(infoJVMDesc, counter, 1, i.JVM.VMName, i.JVM.VMVersion, i.JVM.VMVendor)
}

func (e emitter) node(s *nodeStats) {
	j := s.JVM
	e.emit(jvmThreadsCountDesc, gauge, j.Threads.Count)
	e.emit(jvmThreadsPeakCountDesc, gauge, j.Threads.PeakCount)
	e.emit(memHeapUsedDesc, gauge, j.Mem.HeapUsedInBytes)
	e.emit(memHeapMaxDesc, gauge, j.Mem.HeapMaxInBytes)
	e.emit(memHeapCommittedDesc, gauge, j.Mem.HeapCommittedInBytes)
	e.emit(memNonHeapUsedDesc, gauge, j.Mem.NonHeapUsedInBytes)
	e.emit(memNonHeapCommittedDesc, gauge, j.Mem.NonHeapCommittedInBytes)
	for _, p := range []struct {
		name string
		pool memPool
	}{{"old", j.Mem.Pools.Old}, {"young", j.Mem.Pools.Young}, {"survivor", j.Mem.Pools.Survivor}} {
		e.emit(memPoolPeakUsedDesc, gauge, p.pool.PeakUsedInBytes, p.name)
		e.emit(memPoolUsedDesc, gauge, p.pool.UsedInBytes, p.name)
		e.emit(memPoolPeakMaxDesc, gauge, p.pool.PeakMaxInBytes, p.name)
		e.emit(memPoolMaxDesc, gauge, p.pool.MaxInBytes, p.name)
		e.emit(memPoolCommittedDesc, gauge, p.pool.CommittedInBytes, p.name)
	}
	for _, g := range []struct {
		name string
		gc   gcCollector
	}{{"old", j.GC.Collectors.Old}, {"young", j.GC.Collectors.Young}} {
		e.emit(gcDurationDesc, counter, seconds(g.gc.CollectionTimeInMillis), g.name)
		e.emit(gcCountDesc, gauge, g.gc.CollectionCount, g.name)
	}

	p := s.Process
	e.emit(processOpenFDsDesc, gauge, p.OpenFileDescriptors)
	e.emit(processMaxFDsDesc, gauge, p.MaxFileDescriptors)
	e.emit(processVirtualMemDsc, gauge, p.Mem.TotalVirtualInBytes)
	e.emit(processCPUDesc, counter, seconds(p.CPU.TotalInMillis))
}

func (e emitter) pipeline(id string, p pipeline) {
	e.emit(reloadsDesc, counter, p.Reloads.Successes, id, "success")
	e.emit(reloadsDesc, counter, p.Reloads.Failures, id, "failure")

	if ev := p.Events; ev != nil {
		e.emit(pipelineDurationDesc, counter, seconds(ev.DurationInMillis), id)
		e.emit(pipelineEventsInDesc, counter, ev.In, id)
		e.emit(pipelineEventsFilteredDesc, counter, ev.Filtered, id)
		e.emit(pipelineEventsOutDesc, counter, ev.Out, id)
		if ev.QueuePushDurationInMillis != nil {
			e.emit(queuePushDurationDesc, counter, seconds(*ev.QueuePushDurationInMillis), id)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(p.Flow)) {
		e.optional(flowDesc, gauge, p.Flow[name].Current, id, name)
	}

	for kind, plugins := range map[string][]plugin{"input": p.Plugins.Inputs, "filter": p.Plugins.Filters, "output": p.Plugins.Outputs} {
		for _, pl := range plugins {
			e.plugin(id, kind, pl)
		}
	}

	// The memory queue has no size, capacity or page: BonnierNews skipped it.
	if q := p.Queue; q != nil && q.Type != "memory" {
		maxSize := q.Capacity.MaxQueueSizeInBytes
		if maxSize == nil {
			maxSize = q.MaxQueueSizeInBytes
		}
		e.optional(queueEventsDesc, counter, q.Events, id)
		e.optional(queuePageCapacityDesc, counter, q.Capacity.PageCapacityInBytes, id)
		e.optional(queueMaxSizeDesc, counter, maxSize, id)
		e.optional(queueMaxUnreadEventsDesc, counter, q.Capacity.MaxUnreadEvents, id)
		e.optional(queueSizeDesc, gauge, q.QueueSizeInBytes, id)
	}

	// Logstash reports a dead letter queue only for pipelines that enable it.
	if d := p.DeadLetterQueue; d != nil {
		e.emit(dlqSizeDesc, gauge, d.QueueSizeInBytes, id)
		e.optional(dlqMaxSizeDesc, gauge, d.MaxQueueSizeInBytes, id)
		e.optional(dlqDroppedDesc, counter, d.DroppedEvents, id)
		e.optional(dlqExpiredDesc, counter, d.ExpiredEvents, id)
	}
}

func (e emitter) plugin(pipelineID, kind string, p plugin) {
	labels := []string{pipelineID, p.Name, p.ID, kind}
	with := func(extra string) []string { return append(labels[:4:4], extra) }

	e.optional(pluginEventsInDesc, counter, p.Events.In, labels...)
	e.optional(pluginEventsOutDesc, counter, p.Events.Out, labels...)
	if p.Events.DurationInMillis != nil && kind != "input" {
		e.emit(pluginDurationDesc, counter, seconds(*p.Events.DurationInMillis), labels...)
	}
	e.optional(pluginMatchesDesc, counter, p.Matches, labels...)
	e.optional(pluginFailuresDesc, counter, p.Failures, labels...)

	for _, result := range slices.Sorted(maps.Keys(p.Documents)) {
		e.emit(documentsDesc, counter, p.Documents[result], with(result)...)
	}
	b := p.BulkRequests
	e.optional(bulkRequestsDesc, counter, b.Successes, with("successes")...)
	e.optional(bulkRequestsDesc, counter, b.WithErrors, with("with_errors")...)
	e.optional(bulkRequestsDesc, counter, b.Failures, with("failures")...)
	for _, code := range slices.Sorted(maps.Keys(b.Responses)) {
		e.emit(bulkResponsesDesc, counter, b.Responses[code], with(code)...)
	}
}
