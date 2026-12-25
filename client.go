// Package dashamail provides a concurrent client for DashaMail REST API v2.
package dashamail

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Client can be used concurrently. The token is sent only in the Authorization header.
type Client struct {
	key, base string
	http      *http.Client
	limit     int64
}

// Option configures a client before use.
type Option func(*Client)

// WithHTTPClient copies the supplied client, preserving transport and timeout.
// Redirects are disabled to keep credentials on the configured origin.
func WithHTTPClient(h *http.Client) Option {
	return func(c *Client) {
		if h != nil {
			c.http = h
		}
	}
}

// WithBaseURL changes the v2 API root. Plain HTTP is allowed only on loopback.
func WithBaseURL(base string) Option {
	return func(c *Client) { c.base = strings.TrimRight(base, "/") }
}

// WithResponseLimit sets the maximum buffered response size, in bytes.
func WithResponseLimit(n int64) Option { return func(c *Client) { c.limit = n } }

// NewClient creates a reusable DashaMail client. Configuration is validated before I/O.
func NewClient(key string, options ...Option) *Client {
	c := &Client{key: key, base: "https://api.dashamail.com/v2", http: &http.Client{Timeout: 30 * time.Second}, limit: 64 << 20}
	for _, opt := range options {
		if opt != nil {
			opt(c)
		}
	}
	h := *c.http
	h.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c.http = &h
	return c
}

// Int supplies an optional integer, including an explicit zero.
func Int(n int64) *int64 { return &n }

// APIError represents HTTP or application-level failure. Details may contain private data.
type APIError struct {
	StatusCode int
	Code       int64
	Message    string
	Details    json.RawMessage
	RetryAfter time.Duration
}

func (e *APIError) Error() string {
	return fmt.Sprintf("dashamail: HTTP %d, API code %d: %s", e.StatusCode, e.Code, e.Message)
}

// Integer accepts both integer and decimal string representations in API responses.
type Integer int64

func (n *Integer) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		return nil
	}
	var v string
	if len(b) > 0 && b[0] == '"' {
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
	} else {
		v = string(b)
	}
	i, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return errors.New("dashamail: expected an integer")
	}
	*n = Integer(i)
	return nil
}

// Response contains the typed payload and the unmodified JSON envelope.
type Response[T any] struct {
	Data    T
	Meta    map[string]any
	Message string
	Raw     json.RawMessage
}

// Empty is the result of a successful deletion.
type Empty struct{}

type wireMessage struct {
	Code      Integer         `json:"code"`
	ErrorCode Integer         `json:"err_code"`
	Message   string          `json:"message"`
	Text      string          `json:"text"`
	Details   json.RawMessage `json:"details"`
}
type envelope struct {
	Error    *wireMessage `json:"error"`
	Response *struct {
		Msg  wireMessage     `json:"msg"`
		Data json.RawMessage `json:"data"`
		Meta map[string]any  `json:"meta"`
	} `json:"response"`
	Meta map[string]any `json:"meta"`
}

var errMissingData = errors.New("dashamail: missing response.data")

func segment(id any) (string, error) {
	v := fmt.Sprint(id)
	if v == "" || v == "." || v == ".." {
		return "", errors.New("dashamail: invalid path identifier")
	}
	return url.PathEscape(v), nil
}

func object(params any, merge map[string]any) (map[string]any, error) {
	fields := map[string]any{}
	if params != nil {
		raw, err := json.Marshal(params)
		if err != nil {
			return nil, err
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&fields); err != nil {
			return nil, err
		}
	}
	if fields == nil {
		fields = map[string]any{}
	}
	for k, v := range merge {
		suffix, ok := strings.CutPrefix(k, "merge_")
		n, err := strconv.ParseUint(suffix, 10, 32)
		if !ok || err != nil || n == 0 || strconv.FormatUint(n, 10) != suffix {
			return nil, errors.New("dashamail: expected merge_N with N >= 1")
		}
		fields[k] = v
	}
	return fields, nil
}

func queryValues(params map[string]any) url.Values {
	q := url.Values{}
	for k, v := range params {
		q.Set(k, fmt.Sprint(v))
	}
	return q
}

type payload struct {
	kind string
	body io.Reader
}

func jsonBody(v any) (payload, error) {
	b, err := json.Marshal(v)
	return payload{"application/json", bytes.NewReader(b)}, err
}

func (c *Client) send(ctx context.Context, method, path string, q url.Values, p payload, binary bool) ([]byte, http.Header, int, error) {
	accept := "application/json"
	if binary {
		accept = "image/*"
	}
	return c.sendAccept(ctx, method, path, q, p, accept)
}

func (c *Client) sendAccept(ctx context.Context, method, path string, q url.Values, p payload, accept string) ([]byte, http.Header, int, error) {
	if ctx == nil {
		return nil, nil, 0, invalidParam("context")
	}
	if strings.TrimSpace(c.key) == "" || strings.ContainsAny(c.key, " \r\n\t") {
		return nil, nil, 0, errors.New("dashamail: invalid API key")
	}
	u, err := url.Parse(c.base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" ||
		(u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"))) {
		return nil, nil, 0, errors.New("dashamail: invalid API root")
	}
	if c.limit <= 0 || c.limit >= 1<<63-1 {
		return nil, nil, 0, errors.New("dashamail: invalid response limit")
	}
	target := c.base + path
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, target, p.body)
	if err != nil {
		return nil, nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("User-Agent", "dashamail-go/0.1.0")
	req.Header.Set("Accept", accept)
	if p.kind != "" {
		req.Header.Set("Content-Type", p.kind)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, c.limit+1))
	if err != nil {
		return nil, nil, 0, err
	}
	if int64(len(data)) > c.limit {
		return nil, nil, 0, errors.New("dashamail: response too large")
	}
	return data, resp.Header, resp.StatusCode, nil
}

func retryAfter(s string) time.Duration {
	if n, err := strconv.ParseUint(s, 10, 32); err == nil {
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(s); err == nil {
		if d := time.Until(t); d > 0 {
			return d
		}
	}
	return 0
}

func decode[T any](c *Client, ctx context.Context, method, path string, q url.Values, p payload, empty bool) (*Response[T], error) {
	raw, h, status, err := c.send(ctx, method, path, q, p, false)
	if err != nil {
		return nil, err
	}
	res, err := unpack[T](raw, h, status, empty)
	return res, c.sanitize(err)
}

func unpack[T any](raw []byte, h http.Header, status int, empty bool) (*Response[T], error) {
	out := &Response[T]{Raw: raw}
	if empty && status == 204 {
		return out, nil
	}
	var env envelope
	err := json.Unmarshal(raw, &env)
	msg := wireMessage{}
	if env.Response != nil {
		msg = env.Response.Msg
	}
	if env.Error != nil {
		msg = *env.Error
	}
	if status < 200 || status >= 300 || env.Error != nil || msg.ErrorCode != 0 || msg.Code != 0 {
		code := msg.Code
		if code == 0 {
			code = msg.ErrorCode
		}
		reason := msg.Message
		if reason == "" {
			reason = msg.Text
		}
		if reason == "" {
			reason = http.StatusText(status)
		}
		return nil, &APIError{StatusCode: status, Code: int64(code), Message: reason, Details: msg.Details, RetryAfter: retryAfter(h.Get("Retry-After"))}
	}
	if err != nil {
		return nil, fmt.Errorf("dashamail: invalid JSON envelope: %w", err)
	}
	if env.Response == nil || len(env.Response.Data) == 0 {
		return nil, errMissingData
	}
	data := env.Response.Data
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return nil, errMissingData
	}
	var ack any
	if err := json.Unmarshal(data, &ack); err != nil {
		return nil, fmt.Errorf("dashamail: incompatible response.data: %w", err)
	}
	fields, object := ack.(map[string]any)
	if empty {
		if ack != true {
			if !object || len(fields) == 0 {
				return nil, errors.New("dashamail: missing delete acknowledgement")
			}
		}
	}
	if value, boolean := ack.(bool); boolean && !value {
		return nil, errors.New("dashamail: negative acknowledgement")
	}
	if object {
		for _, key := range []string{"deleted", "success", "ok", "removed"} {
			if v, present := fields[key]; present && v != true && v != float64(1) && v != "1" && v != "true" {
				if empty {
					return nil, errors.New("dashamail: unconfirmed deletion")
				}
				return nil, errors.New("dashamail: negative acknowledgement")
			}
		}
	}
	if !empty {
		if err := json.Unmarshal(data, &out.Data); err != nil {
			return nil, fmt.Errorf("dashamail: incompatible response.data: %w", err)
		}
	}
	out.Meta = env.Response.Meta
	if out.Meta == nil {
		out.Meta = env.Meta
	}
	out.Message = msg.Text
	return out, nil
}

// String prevents exposing the token in ordinary structured diagnostics.
func (Client) String() string { return "dashamail.Client{credentials: [redacted]}" }

// GoString masks credentials when printing with %#v.
func (Client) GoString() string { return "dashamail.Client{credentials: [redacted]}" }

func (c *Client) sanitize(err error) error {
	var api *APIError
	if errors.As(err, &api) && c.key != "" {
		api.Message = strings.ReplaceAll(api.Message, c.key, "[redacted]")
		if bytes.Contains(api.Details, []byte(c.key)) {
			api.Details = nil
		}
	}
	return err
}
