// Package client is a typed client for the Centaur Console bearer API (/api/v1).
package client

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	apiPrefix = "/api/v1"
	pageLimit = 200
)

type Client struct {
	baseURL   string
	apiKey    string
	userAgent string
	host      string
	headers   http.Header
	http      *http.Client
}

type Option func(*Client)

func WithHTTPClient(h *http.Client) Option {
	return func(c *Client) { c.http = h }
}

func WithUserAgent(ua string) Option {
	return func(c *Client) { c.userAgent = ua }
}

// WithHeaders sends extra static headers on every request, e.g. Cloudflare Access
// service token headers. They cannot override Authorization, Accept, User-Agent
// or Content-Type, which the client sets itself. A Host entry is ignored by
// net/http; use WithHost.
func WithHeaders(headers map[string]string) Option {
	return func(c *Client) {
		for k, v := range headers {
			c.headers.Set(k, v)
		}
	}
}

// WithHost sends host as the Host header instead of the endpoint's host, which
// still decides where connections go. For an https endpoint it is also the TLS
// server name, unless WithHTTPClient supplies the client.
func WithHost(host string) Option {
	return func(c *Client) { c.host = host }
}

// New returns a client for the Console at endpoint, e.g. https://console.example.com.
func New(endpoint, apiKey string, opts ...Option) (*Client, error) {
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("endpoint %q must be an http(s) URL", endpoint)
	}
	if apiKey == "" {
		return nil, fmt.Errorf("api key must not be empty")
	}
	c := &Client{
		baseURL:   strings.TrimRight(endpoint, "/"),
		apiKey:    apiKey,
		userAgent: "terraform-provider-centaur",
		headers:   http.Header{},
		http:      &http.Client{Timeout: 30 * time.Second},
	}
	defaultHTTP := c.http
	for _, opt := range opts {
		opt(c)
	}
	if c.host != "" {
		h, err := url.Parse("http://" + c.host)
		if err != nil || h.Host != c.host {
			return nil, fmt.Errorf("host %q must be a host name with an optional port", c.host)
		}
		if u.Scheme == "https" && c.http == defaultHTTP {
			t := &http.Transport{Proxy: http.ProxyFromEnvironment}
			if dt, ok := http.DefaultTransport.(*http.Transport); ok {
				t = dt.Clone()
			}
			t.TLSClientConfig = &tls.Config{ServerName: h.Hostname(), MinVersion: tls.VersionTLS12}
			c.http.Transport = t
		}
	}
	return c, nil
}

type envelope[T any] struct {
	Data T `json:"data"`
}

type listMeta struct {
	Page       int `json:"page"`
	TotalPages int `json:"total_pages"`
}

type listEnvelope[T any] struct {
	Data []T      `json:"data"`
	Meta listMeta `json:"meta"`
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(envelope[any]{Data: body})
		if err != nil {
			return fmt.Errorf("encoding %s %s: %w", method, path, err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return err
	}
	if c.host != "" {
		req.Host = c.host
	}
	for k, v := range c.headers {
		req.Header[k] = v
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	} else {
		req.Header.Del("Content-Type")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("reading %s %s: %w", method, path, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return newAPIError(method, path, resp.StatusCode, raw)
	}
	if out == nil || len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("decoding %s %s: %w", method, path, err)
	}
	return nil
}

func get[T any](ctx context.Context, c *Client, path string) (*T, error) {
	var out envelope[T]
	if err := c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func write[T any](ctx context.Context, c *Client, method, path string, body any) (*T, error) {
	var out envelope[T]
	if err := c.do(ctx, method, path, body, &out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func list[T any](ctx context.Context, c *Client, path string) ([]T, error) {
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	var all []T
	for page := 1; ; page++ {
		var out listEnvelope[T]
		if err := c.do(ctx, http.MethodGet, fmt.Sprintf("%s%spage=%d&limit=%d", path, sep, page, pageLimit), nil, &out); err != nil {
			return nil, err
		}
		all = append(all, out.Data...)
		if page >= out.Meta.TotalPages || len(out.Data) == 0 {
			return all, nil
		}
	}
}

func collectionPath(collection string) string {
	return apiPrefix + "/" + collection
}

func itemPath(collection, id string) string {
	return collectionPath(collection) + "/" + url.PathEscape(id)
}

func lookupPath(collection, foreignID string) string {
	return collectionPath(collection) + "/lookup/" + url.PathEscape(foreignID)
}
