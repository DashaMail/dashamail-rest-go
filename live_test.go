package dashamail

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

// Read-only probes. Execution requires explicit opt-in and a scoped token.
func TestLive(t *testing.T) {
	if os.Getenv("DASHAMAIL_LIVE") != "1" {
		t.Skip("set DASHAMAIL_LIVE=1 to run read-only API checks")
	}
	key := os.Getenv("DASHAMAIL_API_KEY")
	if key == "" {
		t.Fatal("missing DASHAMAIL_API_KEY")
	}
	c := NewClient(key)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	t.Run("Balance", func(t *testing.T) {
		if _, err := c.GetBalance(ctx); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Lists", func(t *testing.T) {
		if _, err := c.GetLists(ctx, &GetListsParams{Limit: Int(1)}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Campaigns", func(t *testing.T) {
		if _, err := c.GetCampaigns(ctx, &GetCampaignsParams{Limit: Int(1)}); err != nil {
			t.Fatal(err)
		}
	})
	if os.Getenv("DASHAMAIL_LIVE_SITES") == "1" {
		t.Run("Sites", func(t *testing.T) {
			if _, err := c.SitesList(ctx); err != nil {
				t.Fatal(err)
			}
		})
	}
	if id := os.Getenv("DASHAMAIL_TRANSACTION_ID"); id != "" {
		t.Run("Transaction", func(t *testing.T) {
			if _, err := c.CheckMessage(ctx, id); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// A read-only authorization probe with a deliberately invalid, synthetic key.
func TestInvalidTokenLive(t *testing.T) {
	if os.Getenv("DASHAMAIL_PROBE") != "1" {
		t.Skip("set DASHAMAIL_PROBE=1 for a real unauthenticated GET")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, err := NewClient("dashamail-invalid-sdk-test").GetBalance(ctx)
	var api *APIError
	if !errors.As(err, &api) || api.StatusCode != 401 || api.Code == 0 {
		t.Fatalf("expected HTTP 401 with nonzero DashaMail code, got %v", err)
	}
	t.Logf("Real GET /v2/account/balance: HTTP %d, API code %d", api.StatusCode, api.Code)
}
