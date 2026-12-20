// Command logstash-exporter exposes Logstash's monitoring API to Prometheus.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	versioncollector "github.com/prometheus/client_golang/prometheus/collectors/version"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/prometheus/common/version"

	"github.com/khzied/logstash-exporter/internal/collector"
)

const shutdownTimeout = 5 * time.Second

type config struct {
	listenAddress    string
	metricsPath      string
	tlsCertFile      string
	tlsKeyFile       string
	logstashEndpoint string
	logstashTimeout  time.Duration
	logLevel         slog.Level
	logJSON          bool
	showVersion      bool
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	err := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "logstash-exporter:", err)
		os.Exit(1)
	}
}

func parseConfig(args []string, stderr io.Writer) (config, error) {
	var c config
	var logFormat string
	fs := flag.NewFlagSet("logstash-exporter", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&c.logstashEndpoint, "logstash.endpoint", "http://localhost:9600",
		"Logstash API address: http:// or https://. For basic authentication use http://user:password@host:9600.")
	fs.DurationVar(&c.logstashTimeout, "logstash.timeout", 10*time.Second, "Timeout for getting stats from Logstash.")
	fs.StringVar(&c.listenAddress, "web.listen-address", ":9198", "Address on which to expose metrics and web interface.")
	fs.StringVar(&c.metricsPath, "web.telemetry-path", "/metrics", "Path under which to expose metrics.")
	fs.StringVar(&c.tlsCertFile, "tls.certfile", "", "TLS certificate file, to serve https instead of http.")
	fs.StringVar(&c.tlsKeyFile, "tls.keyfile", "", "TLS key file, to serve https instead of http.")
	fs.TextVar(&c.logLevel, "log.level", slog.LevelInfo, "Only log messages with the given severity or above: debug, info, warn, error.")
	fs.StringVar(&logFormat, "log.format", "json", "Log format: json or logfmt.")
	fs.BoolVar(&c.showVersion, "version", false, "Show version and exit.")
	if err := fs.Parse(args); err != nil {
		return c, err
	}
	// BonnierNews' exporter took logger URIs such as "logger:stderr?json=true".
	switch {
	case logFormat == "json" || strings.Contains(logFormat, "json=true"):
		c.logJSON = true
	case logFormat == "logfmt" || strings.HasPrefix(logFormat, "logger:"):
	default:
		return c, fmt.Errorf("-log.format: %q is not json or logfmt", logFormat)
	}
	switch {
	case fs.NArg() > 0:
		return c, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	case (c.tlsCertFile == "") != (c.tlsKeyFile == ""):
		return c, errors.New("-tls.certfile and -tls.keyfile must be set together")
	case !strings.HasPrefix(c.metricsPath, "/"):
		return c, errors.New("-web.telemetry-path must start with /")
	case c.logstashTimeout <= 0:
		return c, errors.New("-logstash.timeout must be positive")
	}
	return c, nil
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	cfg, err := parseConfig(args, stderr)
	if err != nil {
		return err
	}
	if cfg.showVersion {
		_, err := fmt.Fprintln(stdout, version.Print("logstash-exporter"))
		return err
	}
	l, err := net.Listen("tcp", cfg.listenAddress)
	if err != nil {
		return err
	}
	opts := &slog.HandlerOptions{Level: cfg.logLevel}
	var handler slog.Handler = slog.NewTextHandler(stderr, opts)
	if cfg.logJSON {
		handler = slog.NewJSONHandler(stderr, opts)
	}
	return serve(ctx, cfg, l, slog.New(handler))
}

// serve answers scrapes on l until ctx is cancelled. It closes l.
func serve(ctx context.Context, cfg config, l net.Listener, log *slog.Logger) error {
	defer l.Close()

	client, err := collector.NewClient(cfg.logstashEndpoint, cfg.logstashTimeout)
	if err != nil {
		return fmt.Errorf("-logstash.endpoint: %w", err)
	}
	reg := prometheus.NewRegistry()
	reg.MustRegister(
		versioncollector.NewCollector("logstash_exporter"), // BonnierNews' metric name
		collector.New(client, log),
	)
	metrics := promhttp.HandlerFor(reg, promhttp.HandlerOpts{
		ErrorLog:      slog.NewLogLogger(log.Handler(), slog.LevelError),
		ErrorHandling: promhttp.ContinueOnError,
	})
	index := fmt.Sprintf("<html><head><title>Logstash Exporter</title></head><body>"+
		"<h1>Logstash Exporter</h1><p><a href=\"%s\">Metrics</a></p></body></html>\n", html.EscapeString(cfg.metricsPath))

	srv := &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelError),
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case cfg.metricsPath:
				metrics.ServeHTTP(w, r)
			case "/":
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				io.WriteString(w, index)
			default:
				http.NotFound(w, r)
			}
		}),
	}

	failed := make(chan error, 1)
	go func() {
		if cfg.tlsCertFile != "" {
			failed <- srv.ServeTLS(l, cfg.tlsCertFile, cfg.tlsKeyFile)
		} else {
			failed <- srv.Serve(l)
		}
	}()
	log.Info("listening", "address", l.Addr().String(), "path", cfg.metricsPath, "version", version.Version)

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	stopCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	return srv.Shutdown(stopCtx)
}
