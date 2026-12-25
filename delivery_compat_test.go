package dashamail

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// The journal and status endpoint may present events in different orders.
func TestWireJournalFilterAndStatusAreIndependent(t *testing.T) {
	ctx := context.Background()
	id := "sdk-order-alias"
	tx := "receipt-732"
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/transactional/messages/" + tx:
			if r.URL.Query().Get("transaction_id") != tx {
				t.Error("wrong receipt identifier")
			}
			fmt.Fprint(w, `{"response":{"data":{"data":{"status":"3","statusname":"Delivered","to":"tester@example.org"},"log":[{"type":"SENT"},{"type":"DELIVERED"}]}}}`)
		case "/v2/transactional/log":
			if r.URL.Query().Get("message_id") != id {
				t.Error("wrong message identifier")
			}
			fmt.Fprint(w, `{"response":{"data":[{"event_type":"DELIVERED","message_id":"sdk-order-alias","email":"tester@example.org","event_time":"2026-12-25 12:00:05"},{"event_type":"SENT","message_id":"sdk-order-alias","email":"tester@example.org","event_time":"2026-12-25 12:00:00"}]}}`)
		default:
			t.Error("unexpected route")
		}
	})
	status, err := c.CheckMessage(ctx, tx)
	if err != nil {
		t.Fatal(err)
	}
	journal, err := c.GetLog(ctx, &GetLogParams{MessageID: &id})
	if err != nil {
		t.Fatal(err)
	}
	if len(journal.Data) != 2 || journal.Data[0].MessageID != id || journal.Data[0].Email != status.Data.Data.To || journal.Data[0].EventType != "DELIVERED" || status.Data.Data.Status != 3 {
		t.Fatal("unrelated journal data")
	}
}

func TestSensitiveResponsesAreNotLost(t *testing.T) {
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"response":{"data":[{"email":"recipient@example.org","merge_39":"value","merge_56":true,"id":"9007199254740993"}]}}`)
	})
	r, err := c.GetMember(context.Background(), 42, "recipient@example.org")
	if err != nil || len(r.Data) != 1 || r.Data[0].ID != 9007199254740993 {
		t.Fatal(err)
	}
	var data struct {
		Response struct {
			Data []map[string]json.RawMessage `json:"data"`
		} `json:"response"`
	}
	if err := json.Unmarshal(r.Raw, &data); err != nil || string(data.Response.Data[0]["merge_39"]) != `"value"` {
		t.Error("unknown merge key lost")
	}
}

func TestRejectedCredentialEcho(t *testing.T) {
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(403)
		fmt.Fprint(w, `{"error":{"code":62,"message":"private-credential","details":{"echo":"private-credential"}}}`)
	})
	_, err := c.GetBalance(context.Background())
	if err == nil || strings.Contains(fmt.Sprintf("%+v %#v %v", c, c, err), "private-credential") {
		t.Fatal("token disclosed")
	}
}

func TestNonJSONDeliveryFailure(t *testing.T) {
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(503)
		fmt.Fprint(w, "<h1>Maintenance</h1>")
	})
	receipt, err := c.SendMessage(context.Background(), &SendMessageParams{To: "user@example.org", FromEmail: "from@example.org", Message: "Hello"})
	if err == nil || receipt != nil {
		t.Fatal("upstream failure reported as a successful send")
	}
}
