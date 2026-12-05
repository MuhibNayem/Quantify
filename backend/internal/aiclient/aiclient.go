// Package aiclient makes authenticated calls from the backend to the Python
// AI service. Every endpoint except /health requires the shared key in the
// X-AI-Service-Key header (see ai-service/service_auth.py).
package aiclient

import (
	"context"
	"io"
	"net/http"
	"strings"
	"time"
)

const KeyHeader = "X-AI-Service-Key"

type Client struct {
	BaseURL string
	Key     string
	HTTP    *http.Client
}

func New(baseURL, key string, timeout time.Duration) *Client {
	return &Client{
		BaseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		Key:     strings.TrimSpace(key),
		HTTP:    &http.Client{Timeout: timeout},
	}
}

// Configured reports whether an AI service URL is set.
func (c *Client) Configured() bool { return c != nil && c.BaseURL != "" }

// Do sends method path (e.g. "/forecast") with an optional JSON body.
func (c *Client) Do(ctx context.Context, method, path string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Key != "" {
		req.Header.Set(KeyHeader, c.Key)
	}
	return c.HTTP.Do(req)
}
