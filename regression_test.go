package dashamail

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSiteUpdateDistinguishesOmittedAndEmptyDomains(t *testing.T) {
	var calls atomic.Int32
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		var body map[string]json.RawMessage
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("request body is not JSON: %v", err)
		}
		switch calls.Add(1) {
		case 1:
			if got := string(body["domains"]); got != "[]" {
				t.Errorf("empty domains were not sent as []: got %q in %s", got, raw)
			}
		case 2:
			if _, present := body["domains"]; present {
				t.Errorf("nil domains must omit the field: %s", raw)
			}
		default:
			t.Errorf("unexpected call %d", calls.Load())
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"response":{"msg":{"err_code":0},"data":{"id":42}}}`)
	})

	empty := []string{}
	if _, err := c.SiteUpdate(context.Background(), 42, &SiteUpdateParams{Domains: &empty}); err != nil {
		t.Fatalf("clear domains: %v", err)
	}
	if _, err := c.SiteUpdate(context.Background(), 42, &SiteUpdateParams{Name: String("Example")}); err != nil {
		t.Fatalf("omit domains: %v", err)
	}
	if calls.Load() != 2 {
		t.Fatalf("expected two updates, got %d", calls.Load())
	}
}

func TestAllImageMethodsValidatePresenceFlags(t *testing.T) {
	ctx := context.Background()
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("invalid image options should be rejected before the request")
	})

	for _, params := range []*OptimizeImageParams{
		{Image: String("eA=="), Resize: Int(2)},
		{Image: String("eA=="), Lossy: Int(-1)},
	} {
		if _, err := c.OptimizeImage(ctx, params); err == nil {
			t.Error("OptimizeImage accepted an invalid presence flag")
		}
		if _, err := c.OptimizeImageBinary(ctx, params); err == nil {
			t.Error("OptimizeImageBinary accepted an invalid presence flag")
		}
	}

	for _, params := range []*OptimizeImageParams{
		{Resize: Int(2)},
		{Lossy: Int(-1)},
	} {
		if _, err := c.OptimizeMultipart(ctx, "test.png", "image/png", strings.NewReader("source"), params); err == nil {
			t.Error("OptimizeMultipart accepted an invalid presence flag")
		}
		if _, err := c.OptimizeMultipartBinary(ctx, "test.png", "image/png", strings.NewReader("source"), params); err == nil {
			t.Error("OptimizeMultipartBinary accepted an invalid presence flag")
		}
	}
}
