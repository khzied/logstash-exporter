package collector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// maxResponseBytes bounds what is read from Logstash. A node with many
// pipelines and plugins can reply with a few hundred KiB.
const maxResponseBytes = 32 << 20

// Client reads Logstash's monitoring API.
type Client struct {
	http    *http.Client
	base    *url.URL
	timeout time.Duration
}

// NewClient accepts http:// and https:// URIs. User and password in the URI
// are sent with basic authentication. The timeout covers a whole scrape.
func NewClient(uri string, timeout time.Duration) (*Client, error) {
	u, err := url.Parse(uri)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("unsupported scheme %q: use http or https", u.Scheme)
	}
	if u.Hostname() == "" {
		return nil, errors.New("missing host")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	return &Client{http: &http.Client{Transport: transport}, base: u, timeout: timeout}, nil
}

// fetch reads /_node and /_node/stats, and reports the duration of each call
// to observe.
func (c *Client) fetch(observe func(name string, d time.Duration, err error)) (*nodeInfo, *nodeStats, error) {
	ctx, cancel := context.WithTimeout(context.Background(), c.timeout)
	defer cancel()

	timed := func(name, path string, into any) error {
		start := time.Now()
		err := c.get(ctx, path, into)
		observe(name, time.Since(start), err)
		return err
	}
	info := &nodeInfo{}
	if err := timed("info", "/_node", info); err != nil {
		return nil, nil, err
	}
	stats := &nodeStats{}
	if err := timed("node", "/_node/stats", stats); err != nil {
		return nil, nil, err
	}
	if info.Version == "" || stats.JVM == nil || stats.Process == nil {
		return nil, nil, errors.New("reply is not from Logstash: no version, jvm or process section")
	}
	return info, stats, nil
}

func (c *Client) get(ctx context.Context, path string, into any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base.JoinPath(path).String(), nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: unexpected status %s", path, resp.Status)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes)).Decode(into); err != nil {
		return fmt.Errorf("GET %s: decode reply: %w", path, err)
	}
	return nil
}
