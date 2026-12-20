package collector

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	dto "github.com/prometheus/client_model/go"
)

const down = `
# HELP logstash_up Whether the last scrape could read Logstash (1) or not (0).
# TYPE logstash_up gauge
logstash_up 0
`

const durationsName = "logstash_exporter_scrape_duration_seconds"

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// logstash mimics the two Logstash endpoints the exporter reads.
func logstash(node, stats string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/_node", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, node) })
	mux.HandleFunc("/_node/stats", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, stats) })
	return mux
}

func distinct(t *testing.T) http.Handler {
	return logstash(fixture(t, "node-distinct.json"), fixture(t, "stats-distinct.json"))
}

func version(t *testing.T, v string) http.Handler {
	return logstash(fixture(t, "node-"+v+".json"), fixture(t, "stats-"+v+".json"))
}

func serve(t *testing.T, h http.Handler) string {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL
}

func newRegistry(t *testing.T, uri string) *prometheus.Registry {
	t.Helper()
	return newRegistryWithLog(t, uri, slog.New(slog.DiscardHandler))
}

func newRegistryWithLog(t *testing.T, uri string, log *slog.Logger) *prometheus.Registry {
	t.Helper()
	client, err := NewClient(uri, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	reg := prometheus.NewPedanticRegistry()
	reg.MustRegister(New(client, log))
	return reg
}

// namesIn lists the metric names of a text exposition.
func namesIn(prom string) []string {
	var names []string
	for _, m := range regexp.MustCompile(`(?m)^# TYPE (\S+)`).FindAllStringSubmatch(prom, -1) {
		names = append(names, m[1])
	}
	return names
}

// expect compares the metrics named in want, ignoring the scrape durations,
// whose values vary.
func expect(t *testing.T, reg prometheus.Gatherer, want string) {
	t.Helper()
	if err := testutil.GatherAndCompare(reg, strings.NewReader(want), namesIn(want)...); err != nil {
		t.Error(err)
	}
}

// Every metric must keep BonnierNews' name, type, labels and help, read the
// right JSON field (each field in the fixture has a distinct value; 9999
// marks fields that must not be exported), and nothing else may be exported.
func TestMetricsMatchExpected(t *testing.T) {
	want := fixture(t, "expected.prom")
	reg := newRegistry(t, serve(t, distinct(t)))
	expect(t, reg, want)

	families, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	allowed := append(namesIn(want), durationsName)
	for _, f := range families {
		if !slices.Contains(allowed, f.GetName()) {
			t.Errorf("unexpected metric %s", f.GetName())
		}
	}
	if strings.Contains(want, "9999") {
		t.Error("expected.prom contains a value that must not be exported")
	}
}

// onlyPipeline drops the series of other pipelines.
type onlyPipeline struct {
	prometheus.Gatherer
	id string
}

func (o onlyPipeline) Gather() ([]*dto.MetricFamily, error) {
	families, err := o.Gatherer.Gather()
	for _, f := range families {
		f.Metric = slices.DeleteFunc(f.Metric, func(m *dto.Metric) bool {
			return slices.ContainsFunc(m.GetLabel(), func(l *dto.LabelPair) bool {
				return l.GetName() == "pipeline" && l.GetValue() != o.id
			})
		})
	}
	return families, err
}

// BonnierNews' exporter has the same metric names: this pins the list, so a
// rename shows up as a test failure.
func TestBonnierNewsMetricNames(t *testing.T) {
	bonnier := []string{
		"logstash_info_node", "logstash_info_os", "logstash_info_jvm",
		"logstash_node_jvm_threads_count", "logstash_node_jvm_threads_peak_count",
		"logstash_node_mem_heap_used_bytes", "logstash_node_mem_heap_committed_bytes", "logstash_node_mem_heap_max_bytes",
		"logstash_node_mem_nonheap_used_bytes", "logstash_node_mem_nonheap_committed_bytes",
		"logstash_node_mem_pool_used_bytes", "logstash_node_mem_pool_peak_used_bytes", "logstash_node_mem_pool_peak_max_bytes",
		"logstash_node_mem_pool_max_bytes", "logstash_node_mem_pool_committed_bytes",
		"logstash_node_gc_collection_duration_seconds_total", "logstash_node_gc_collection_total",
		"logstash_node_process_open_filedescriptors", "logstash_node_process_max_filedescriptors",
		"logstash_node_process_mem_total_virtual_bytes", "logstash_node_process_cpu_total_seconds_total",
		"logstash_node_pipeline_duration_seconds_total", "logstash_node_pipeline_events_in_total",
		"logstash_node_pipeline_events_filtered_total", "logstash_node_pipeline_events_out_total",
		"logstash_node_plugin_duration_seconds_total", "logstash_node_plugin_events_in_total",
		"logstash_node_plugin_events_out_total", "logstash_node_plugin_matches_total", "logstash_node_plugin_failures_total",
		"logstash_node_queue_events", "logstash_node_queue_page_capacity_bytes", "logstash_node_queue_max_size_bytes",
		"logstash_node_queue_max_unread_events", "logstash_node_dead_letter_queue_size_bytes",
	}
	got := namesIn(fixture(t, "expected.prom"))
	for _, name := range bonnier {
		if !slices.Contains(got, name) {
			t.Errorf("%s is missing", name)
		}
	}
}

// Stats captured from real Logstash containers: pipeline "main" read 200
// lines and dropped the 20 that end in 0; pipeline "pq" has a persisted queue
// and a dead letter queue, and sends to Elasticsearch; pipeline "nodlq" has
// neither. In the 8.19 capture, Elasticsearch had rejected documents.
func TestRealLogstashVersions(t *testing.T) {
	for _, v := range []string{"7.17", "8.0", "8.19", "9.0", "9.6"} {
		t.Run(v, func(t *testing.T) {
			reg := newRegistry(t, serve(t, version(t, v)))
			expect(t, onlyPipeline{reg, "main"}, `
# HELP logstash_up Whether the last scrape could read Logstash (1) or not (0).
# TYPE logstash_up gauge
logstash_up 1
# HELP logstash_node_pipeline_events_in_total pipeline_events_in_total
# TYPE logstash_node_pipeline_events_in_total counter
logstash_node_pipeline_events_in_total{pipeline="main"} 200
# HELP logstash_node_pipeline_events_out_total pipeline_events_out_total
# TYPE logstash_node_pipeline_events_out_total counter
logstash_node_pipeline_events_out_total{pipeline="main"} 180
# HELP logstash_node_plugin_events_out_total plugin_events_out
# TYPE logstash_node_plugin_events_out_total counter
logstash_node_plugin_events_out_total{pipeline="main",plugin="drop",plugin_id="drop_tens",plugin_type="filter"} 0
logstash_node_plugin_events_out_total{pipeline="main",plugin="file",plugin_id="logs",plugin_type="input"} 200
logstash_node_plugin_events_out_total{pipeline="main",plugin="file",plugin_id="out",plugin_type="output"} 180
logstash_node_plugin_events_out_total{pipeline="main",plugin="grok",plugin_id="parse",plugin_type="filter"} 200
`)
			// Values that depend on the run: only check that they are there.
			for name, want := range map[string]int{
				"logstash_info_node":                             1,
				"logstash_node_queue_max_size_bytes":             1, // pq
				"logstash_node_queue_size_bytes":                 1,
				"logstash_node_dead_letter_queue_size_bytes":     1,
				"logstash_node_dead_letter_queue_max_size_bytes": 1,
				"logstash_node_plugin_documents_total":           1, // es: successes
				"logstash_node_pipeline_reloads_total":           6, // 3 pipelines x 2 results
			} {
				switch {
				case (v == "7.17" || v == "8.0") && name == "logstash_node_dead_letter_queue_max_size_bytes":
					want = 0 // not reported
				case v == "8.19" && name == "logstash_node_plugin_documents_total":
					want = 3 // also dlq_routed, in pq and nodlq
				}
				got, err := testutil.GatherAndCount(reg, name)
				if err != nil {
					t.Fatal(err)
				}
				if got != want {
					t.Errorf("%s: %d series, want %d", name, got, want)
				}
			}
		})
	}
}

// Logstash before 8.5 has no flow metrics: they must be absent, not 0.
func TestFlowMetricsOnlyWhereReported(t *testing.T) {
	for v, want := range map[string]int{"7.17": 0, "8.0": 0, "8.19": 20, "9.0": 20, "9.6": 20} {
		got, err := testutil.GatherAndCount(newRegistry(t, serve(t, version(t, v))), "logstash_node_pipeline_flow")
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s: %d flow series, want %d", v, got, want)
		}
	}
}

// Captured from Logstash 8.19 with a syntax error in pipeline "main": it is
// listed with null events, queue and flow, and one reload failure.
func TestPipelineThatFailedToStart(t *testing.T) {
	reg := newRegistry(t, serve(t, logstash(fixture(t, "node-8.19.json"), fixture(t, "stats-8.19-failed-pipeline.json"))))
	expect(t, reg, `
# HELP logstash_node_pipeline_reloads_total Pipeline loads and reloads, by result. A pipeline that fails to start counts one failure.
# TYPE logstash_node_pipeline_reloads_total counter
logstash_node_pipeline_reloads_total{pipeline="main",result="failure"} 1
logstash_node_pipeline_reloads_total{pipeline="main",result="success"} 0
logstash_node_pipeline_reloads_total{pipeline="pq",result="failure"} 0
logstash_node_pipeline_reloads_total{pipeline="pq",result="success"} 0
`)
	families, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range families {
		for _, m := range f.GetMetric() {
			for _, l := range m.GetLabel() {
				if l.GetName() == "pipeline" && l.GetValue() == "main" && f.GetName() != "logstash_node_pipeline_reloads_total" {
					t.Errorf("%s exported for the failed pipeline", f.GetName())
				}
			}
		}
	}
}

func TestTargetDown(t *testing.T) {
	node, stats := fixture(t, "node-distinct.json"), fixture(t, "stats-distinct.json")
	status := func(code int) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(code)
			distinct(t).ServeHTTP(w, r) // valid body, bad status
		})
	}
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()

	for name, uri := range map[string]string{
		"connection refused": closed.URL,
		"http 500":           serve(t, status(500)),
		"http 401":           serve(t, status(401)),
		"invalid json":       serve(t, logstash(node, "{not json")),
		"not logstash":       serve(t, logstash("{}", "{}")),
		"stats without jvm":  serve(t, logstash(node, `{"process":{},"pipelines":{}}`)),
		"no stats endpoint": serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/_node" {
				http.NotFound(w, r)
				return
			}
			io.WriteString(w, node)
		})),
		"no node endpoint": serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/_node/stats" {
				http.NotFound(w, r)
				return
			}
			io.WriteString(w, stats)
		})),
		"other service on url": serve(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, `{"ok":true}`) })),
	} {
		t.Run(name, func(t *testing.T) { expect(t, newRegistry(t, uri), down) })
	}
}

func TestTimeout(t *testing.T) {
	uri := serve(t, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	client, err := NewClient(uri, 50*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	reg := prometheus.NewRegistry()
	reg.MustRegister(New(client, slog.New(slog.DiscardHandler)))
	start := time.Now()
	expect(t, reg, down)
	if d := time.Since(start); d > time.Second {
		t.Errorf("scrape took %s, want about 50ms", d)
	}
}

// BonnierNews' summary: one series per API call and result.
func TestScrapeDurations(t *testing.T) {
	var fail atomic.Bool
	uri := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() && r.URL.Path == "/_node/stats" {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		distinct(t).ServeHTTP(w, r)
	}))
	reg := newRegistry(t, uri)
	if _, err := reg.Gather(); err != nil {
		t.Fatal(err)
	}
	fail.Store(true)
	families, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]uint64{}
	for _, f := range families {
		if f.GetName() != durationsName {
			continue
		}
		for _, m := range f.GetMetric() {
			var key []string
			for _, l := range m.GetLabel() {
				key = append(key, l.GetName()+"="+l.GetValue())
			}
			got[strings.Join(key, ",")] = m.GetSummary().GetSampleCount()
		}
	}
	want := map[string]uint64{
		"collector=info,result=success": 2,
		"collector=node,result=success": 1,
		"collector=node,result=error":   1,
	}
	if len(got) != len(want) {
		t.Errorf("got %v, want %v", got, want)
	}
	for k, n := range want {
		if got[k] != n {
			t.Errorf("%s: %d observations, want %d", k, got[k], n)
		}
	}
}

// The same collector must notice Logstash going away and coming back, and
// must not repeat values from an earlier scrape.
func TestRecoveryWithoutStaleValues(t *testing.T) {
	var body atomic.Pointer[string]
	set := func(s string) { body.Store(&s) }
	node := fixture(t, "node-distinct.json")
	uri := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if *body.Load() == "" {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		logstash(node, *body.Load()).ServeHTTP(w, r)
	}))
	reg := newRegistry(t, uri)

	set("")
	expect(t, reg, down)
	set(fixture(t, "stats-distinct.json"))
	expect(t, reg, fixture(t, "expected.prom"))
	set(`{"jvm":{},"process":{},"pipelines":{}}`)
	if n, err := testutil.GatherAndCount(reg, "logstash_node_pipeline_events_in_total"); err != nil || n != 0 {
		t.Errorf("%d pipeline series after the pipelines went away (err %v), want 0", n, err)
	}
	set("")
	expect(t, reg, down)
}

// Meaningful under -race.
func TestConcurrentScrapes(t *testing.T) {
	reg := newRegistry(t, serve(t, distinct(t)))
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if _, err := reg.Gather(); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}

// Logstash's API can require basic authentication. The password must not
// appear in the logs.
func TestBasicAuth(t *testing.T) {
	uri := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "monitor" || p != "s3cret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		distinct(t).ServeHTTP(w, r)
	}))
	withAuth := strings.Replace(uri, "http://", "http://monitor:s3cret@", 1)
	expect(t, newRegistry(t, withAuth), fixture(t, "expected.prom"))

	var logs bytes.Buffer
	wrong := strings.Replace(uri, "http://", "http://monitor:wrong@", 1)
	expect(t, newRegistryWithLog(t, wrong, slog.New(slog.NewTextHandler(&logs, nil))), down)

	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	refused := strings.Replace(closed.URL, "http://", "http://monitor:wrong@", 1)
	expect(t, newRegistryWithLog(t, refused, slog.New(slog.NewTextHandler(&logs, nil))), down)
	if logs.Len() == 0 || strings.Contains(logs.String(), "wrong") {
		t.Errorf("logs must report the failures without the password: %q", logs.String())
	}
}

func TestNewClientRejectsBadURI(t *testing.T) {
	for _, uri := range []string{"", "localhost:9600", "ftp://localhost", "http://", "unix:///tmp/ls.sock", "http://[::1"} {
		if _, err := NewClient(uri, time.Second); err == nil {
			t.Errorf("NewClient(%q) succeeded, want an error", uri)
		}
	}
}

func TestTrailingSlashInURI(t *testing.T) {
	expect(t, newRegistry(t, serve(t, distinct(t))+"/"), fixture(t, "expected.prom"))
}
