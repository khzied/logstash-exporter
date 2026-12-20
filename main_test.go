package main

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/pem"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(b)
}

// start runs the exporter on a free port and checks that it stops cleanly.
func start(t *testing.T, args ...string) string {
	t.Helper()
	cfg, err := parseConfig(args, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serve(ctx, cfg, l, slog.New(slog.DiscardHandler)) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("serve returned %v after cancellation, want nil", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("exporter did not shut down")
		}
	})
	return "http://" + l.Addr().String()
}

func TestServesMetricsAndIndex(t *testing.T) {
	ls := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_node/stats" {
			io.WriteString(w, `{"jvm":{},"process":{},"pipelines":{"main":{"events":{"in":7}}}}`)
			return
		}
		io.WriteString(w, `{"version":"9.6.0"}`)
	}))
	defer ls.Close()
	base := start(t, "-logstash.endpoint", ls.URL, "-web.telemetry-path", "/custom")

	code, body := get(t, base+"/custom")
	if code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	for _, want := range []string{"logstash_up 1\n", `logstash_node_pipeline_events_in_total{pipeline="main"} 7`,
		`logstash_info_node{version="9.6.0"} 1`, "logstash_exporter_build_info{", "logstash_exporter_scrape_duration_seconds_count{"} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics lack %q", want)
		}
	}
	if code, body := get(t, base+"/"); code != http.StatusOK || !strings.Contains(body, `href="/custom"`) {
		t.Errorf("index: status %d, body %q", code, body)
	}
	if code, _ := get(t, base+"/nope"); code != http.StatusNotFound {
		t.Errorf("unknown path: status %d, want 404", code)
	}
}

// BonnierNews' exporter had no up metric: a dead Logstash looked like an idle one.
func TestServesWhileLogstashIsDown(t *testing.T) {
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	base := start(t, "-logstash.endpoint", closed.URL)
	if code, body := get(t, base+"/metrics"); code != http.StatusOK || !strings.Contains(body, "logstash_up 0\n") {
		t.Errorf("status %d, body %q", code, body)
	}
}

func TestTelemetryPathCanBeRoot(t *testing.T) {
	base := start(t, "-web.telemetry-path", "/", "-logstash.endpoint", "http://127.0.0.1:1")
	if _, body := get(t, base+"/"); !strings.Contains(body, "logstash_up 0\n") {
		t.Errorf("body %q", body)
	}
}

func TestDefaults(t *testing.T) {
	cfg, err := parseConfig(nil, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	want := config{
		listenAddress: ":9198", metricsPath: "/metrics",
		logstashEndpoint: "http://localhost:9600", logstashTimeout: 10 * time.Second,
		logLevel: slog.LevelInfo, logJSON: true,
	}
	if cfg != want {
		t.Errorf("got %+v, want %+v", cfg, want)
	}
}

func TestInvalidConfig(t *testing.T) {
	for _, args := range [][]string{
		{"-tls.certfile", "cert.pem"},
		{"-tls.keyfile", "key.pem"},
		{"-web.telemetry-path", "metrics"},
		{"-logstash.timeout", "0s"},
		{"-log.level", "verbose"},
		{"-log.format", "xml"},
		{"-unknown"},
		{"stray"},
	} {
		if _, err := parseConfig(args, io.Discard); err == nil {
			t.Errorf("parseConfig(%q) succeeded, want an error", args)
		}
	}
	if err := run(context.Background(), []string{"-logstash.endpoint", "ftp://x", "-web.listen-address", "127.0.0.1:0"}, io.Discard, io.Discard); err == nil {
		t.Error("bad logstash.endpoint accepted")
	}
}

// Command lines written for BonnierNews' exporter must keep working: its
// flag library accepted --flag, --log.level and logger URIs in --log.format.
func TestBonnierNewsFlags(t *testing.T) {
	cfg, err := parseConfig([]string{"--logstash.endpoint", "http://ls:9600", "--web.listen-address", ":1234",
		"--log.level", "debug", "--log.format", "logger:stderr"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.logstashEndpoint != "http://ls:9600" || cfg.listenAddress != ":1234" || cfg.logLevel != slog.LevelDebug || cfg.logJSON {
		t.Errorf("got %+v", cfg)
	}
	if cfg, err := parseConfig([]string{"--log.format", "logger:stdout?json=true"}, io.Discard); err != nil || !cfg.logJSON {
		t.Errorf("json logger URI: %+v, %v", cfg, err)
	}
}

// Logs go to stderr, as text or JSON.
func TestLogFormats(t *testing.T) {
	for format, prefix := range map[string]string{"json": "{", "logfmt": "time="} {
		var stderr bytes.Buffer
		ctx, cancel := context.WithCancel(context.Background())
		cancel() // shut down right after start
		if err := run(ctx, []string{"-log.format", format, "-web.listen-address", "127.0.0.1:0"}, io.Discard, &stderr); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(stderr.String(), prefix) {
			t.Errorf("%s: logs start with %q", format, stderr.String())
		}
	}
}

func TestVersionFlag(t *testing.T) {
	var out bytes.Buffer
	if err := run(context.Background(), []string{"-version"}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "logstash-exporter, version") {
		t.Errorf("got %q", out.String())
	}
}

func TestServesTLS(t *testing.T) {
	// Borrow httptest's built-in certificate, which its client trusts.
	donor := httptest.NewTLSServer(http.NotFoundHandler())
	defer donor.Close()
	pair := donor.TLS.Certificates[0]
	key, err := x509.MarshalPKCS8PrivateKey(pair.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name, kind string, der []byte) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der}), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	base := start(t, "-logstash.endpoint", "http://127.0.0.1:1",
		"-tls.certfile", write("cert.pem", "CERTIFICATE", pair.Certificate[0]),
		"-tls.keyfile", write("key.pem", "PRIVATE KEY", key))

	client := donor.Client()
	defer client.CloseIdleConnections()
	resp, err := client.Get(strings.Replace(base, "http://", "https://", 1) + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status %d, want 200", resp.StatusCode)
	}
}
