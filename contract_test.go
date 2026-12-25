package dashamail

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func readParams(t *testing.T, data string, dest any) {
	t.Helper()
	if err := json.Unmarshal([]byte(data), dest); err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal([]byte(data), &fields); err != nil {
		t.Fatal(err)
	}
	merge := reflect.ValueOf(dest).Elem().FieldByName("Merge")
	if merge.IsValid() && merge.Kind() == reflect.Map {
		m := map[string]any{}
		for k, v := range fields {
			if strings.HasPrefix(k, "merge_") && k != "merge_0" {
				m[k] = v
			}
		}
		merge.Set(reflect.ValueOf(m))
	}
}

func contract(t *testing.T, method, path, query, body string, status int, result string) (*Client, context.Context) {
	t.Helper()
	var seen atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.Add(1)
		if r.Method != method || r.URL.EscapedPath() != "/v2"+path {
			t.Errorf("got %s %s, expected %s %s", r.Method, r.URL.EscapedPath(), method, path)
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Error("wrong bearer header")
		}
		want := url.Values{}
		if query != "" {
			var fields map[string]any
			if err := json.Unmarshal([]byte(query), &fields); err != nil {
				t.Error(err)
			}
			for k, v := range fields {
				want.Set(k, fmt.Sprint(v))
			}
		}
		if !reflect.DeepEqual(r.URL.Query(), want) {
			t.Errorf("query: got %v, want %v", r.URL.Query(), want)
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		if body != "" {
			if r.Header.Get("Content-Type") != "application/json" {
				t.Error("expected JSON")
			}
			var sent, expected any
			if json.Unmarshal(raw, &sent) != nil || json.Unmarshal([]byte(body), &expected) != nil || !reflect.DeepEqual(sent, expected) {
				t.Errorf("got %s, expected %s", raw, body)
			}
		} else if len(raw) != 0 {
			t.Errorf("unexpected request body %s", raw)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if result != "" {
			io.WriteString(w, result)
		}
	}))
	t.Cleanup(func() {
		server.Close()
		if seen.Load() != 1 {
			t.Errorf("expected 1 call, got %d", seen.Load())
		}
	})
	return NewClient("test-key", WithBaseURL(server.URL+"/v2")), context.Background()
}
