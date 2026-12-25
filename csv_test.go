package dashamail

import (
	"context"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
)

func TestSiteCSVExportsRawTable(t *testing.T) {
	var calls atomic.Int32
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Accept") != "text/csv" || r.URL.Query().Get("format") != "csv" {
			t.Error("CSV headers or format query missing")
		}
		w.Header().Set("Content-Type", "text/csv; charset=UTF-8")
		switch r.URL.Path {
		case "/v2/sites/7/leads":
			io.WriteString(w, "id,email\n1,a@example.org\n")
		case "/v2/sites/7/visitors":
			io.WriteString(w, "id,name\nb,Alice\n")
		default:
			t.Error("unexpected path")
		}
	})
	leads, err := c.SiteLeadsCSV(context.Background(), 7, &SiteLeadsParams{Search: String("a@example.org")})
	if err != nil || string(leads.CSV) != "id,email\n1,a@example.org\n" || leads.ContentType != "text/csv" {
		t.Fatalf("leads CSV: %#v, %v", leads, err)
	}
	visitors, err := c.SiteVisitorsCSV(context.Background(), 7, nil)
	if err != nil || string(visitors.CSV) != "id,name\nb,Alice\n" || visitors.ContentType != "text/csv" {
		t.Fatalf("visitors CSV: %#v, %v", visitors, err)
	}
	if calls.Load() != 2 {
		t.Errorf("expected two CSV requests, got %d", calls.Load())
	}

	if _, err := c.SiteLeads(context.Background(), 7, &SiteLeadsParams{Format: String("csv")}); err == nil {
		t.Error("JSON method accepted format=csv")
	}
	if _, err := c.SiteVisitors(context.Background(), 7, &SiteVisitorsParams{Format: String("csv")}); err == nil {
		t.Error("JSON method accepted format=csv")
	}
	if calls.Load() != 2 {
		t.Error("format=csv on JSON methods must fail before HTTP")
	}
}
