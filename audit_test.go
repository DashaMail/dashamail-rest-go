package dashamail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// An independent route inventory. Do not rely on the generated route table for expected values.
func TestPinnedWireInventory(t *testing.T) {
	var contract struct {
		Paths map[string]map[string]struct {
			ID        string                     `json:"operationId"`
			Responses map[string]json.RawMessage `json:"responses"`
		} `json:"paths"`
	}
	raw, err := os.ReadFile("spec/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &contract); err != nil {
		t.Fatal(err)
	}
	type route struct{ method, path string }
	expected := map[route]bool{}
	dynamic := regexp.MustCompile(`\{[a-zA-Z0-9_]+\}`)
	for path, group := range contract.Paths {
		for verb, op := range group {
			if op.ID == "" {
				continue
			}
			expected[route{strings.ToUpper(verb), dynamic.ReplaceAllString(path, "{}")}] = true
		}
	}
	if len(expected) != 177 {
		t.Fatal("wire inventory unexpectedly changed", len(expected))
	}
	raw, err = os.ReadFile("contract_gen_test.go")
	if err != nil {
		t.Fatal(err)
	}
	fixtures := regexp.MustCompile(`contract\(t, "([A-Z]+)", "([^"]+)"`).FindAllStringSubmatch(string(raw), -1)
	if len(fixtures) != 177 {
		t.Fatal("missing HTTP fixture", len(fixtures))
	}
	for _, f := range fixtures {
		p := strings.Split(f[2], "/")
		for i, s := range p {
			if s == "7" || s == "alpha-7" {
				p[i] = "{}"
			}
		}
		k := route{f[1], strings.Join(p, "/")}
		if !expected[k] {
			t.Errorf("unknown or duplicate route %s %s", k.method, k.path)
		}
		delete(expected, k)
	}
	if len(expected) != 0 {
		t.Errorf("%d missing contract operations", len(expected))
	}
}

func TestSendNeedsTransactionID(t *testing.T) {
	for _, data := range []string{"null", "{}", `{"transaction_id":""}`, `{"transaction_id":"   "}`} {
		c := mock(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(201)
			fmt.Fprintf(w, `{"response":{"data":%s}}`, data)
		})
		response, err := c.SendMessage(context.Background(), &SendMessageParams{To: "user@example.org", FromEmail: "sender@example.org", Message: "example"})
		if response != nil || !errors.Is(err, ErrUnknownReceipt) {
			t.Error("empty receipt silently accepted", err)
		}
	}
}

func TestDeliveryIndexing(t *testing.T) {
	var calls atomic.Int32
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Query().Get("transaction_id") != "sdk-test" || r.URL.Path != "/v2/transactional/messages/sdk-test" {
			t.Error("unexpected operation")
		}
		switch calls.Add(1) {
		case 1:
			w.WriteHeader(404)
			io.WriteString(w, `{"error":{"code":4,"message":"not ready"}}`)
		case 2:
			io.WriteString(w, `{"response":{"data":{"data":{"status":"5","statusname":"Sent"}}}}`)
		case 3:
			io.WriteString(w, `{"response":{"data":{"data":{"status":3,"statusname":"Delivered","dateopened":"2026-01-02T03:04:05Z"},"log":[{"type":"SENT"},{"type":"DELIVERED"}]}}}`)
		default:
			t.Error("extra poll")
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got, err := c.WaitForDelivery(ctx, "sdk-test", time.Millisecond)
	if err != nil || got.Data.Data.Status != 3 || len(got.Data.Log) != 2 || got.Data.Data.Dateopened == "" || calls.Load() != 3 {
		t.Fatal("delivery transition", err)
	}
}

func TestDeliveryTerminalRejection(t *testing.T) {
	var calls atomic.Int32
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, `{"response":{"data":{"data":{"status":4,"statusname":"Bounced"}}}}`)
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	got, err := c.WaitForDelivery(ctx, "bounce", time.Millisecond)
	if err != nil || got.Data.Data.Status != 4 || calls.Load() != 1 {
		t.Fatal("bounce must be returned to caller", err)
	}
}

func TestDeliveryRespectsScopesAndLimits(t *testing.T) {
	for _, code := range []int{401, 403, 429, 500, 502, 404} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			var calls atomic.Int32
			c := mock(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.WriteHeader(code)
				io.WriteString(w, `{"error":{"code":62,"message":"failure"}}`)
			})
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			_, err := c.WaitForDelivery(ctx, "example", time.Millisecond)
			var wire *APIError
			if !errors.As(err, &wire) || wire.StatusCode != code || wire.Code != 62 || calls.Load() != 1 {
				t.Error(err)
			}
		})
	}
}

func TestBoundedPolling(t *testing.T) {
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"response":{"data":{"data":{"status":5,"statusname":"Sent"}}}}`)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 75*time.Millisecond)
	defer cancel()
	if _, err := c.WaitForDelivery(ctx, "existing", time.Minute); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if _, err := c.WaitForDelivery(context.Background(), "existing", time.Second); err == nil {
		t.Fatal("missing deadline")
	}
	if _, err := c.WaitForDelivery(ctx, "existing", 0); err == nil {
		t.Fatal("invalid interval")
	}
}
func TestMalformedDeleteSuccess(t *testing.T) {
	for _, data := range []string{"{}", `{"deleted":0}`, `{"success":false}`, `{"deleted":"false"}`, `{"ok":null}`, `{"removed":false}`} {
		if _, err := unpack[Empty]([]byte(`{"response":{"data":`+data+`}}`), nil, 200, true); err == nil {
			t.Fatalf("invalid deletion acknowledgement %s", data)
		}
	}
}

func TestQueryOmittedVsZero(t *testing.T) {
	var calls atomic.Int32
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if n == 1 && r.URL.RawQuery != "" || n == 2 && r.URL.RawQuery != "limit=5&offset=0" {
			t.Error("zero/omitted values lost")
		}
		io.WriteString(w, `{"response":{"data":[]}}`)
	})
	if _, err := c.GetLists(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetLists(context.Background(), &GetListsParams{Limit: Int(5), Offset: Int(0)}); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Fatal("two independent requests expected")
	}
}

func TestUnexpectedRedirectIsNotFollowed(t *testing.T) {
	var escaped atomic.Bool
	dest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { escaped.Store(true) }))
	defer dest.Close()
	transport := &http.Client{Timeout: time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return nil }}
	c := mock(t, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, dest.URL, http.StatusFound) }, WithHTTPClient(transport))
	_, err := c.GetBalance(context.Background())
	if err == nil || escaped.Load() {
		t.Fatal("unexpected second request")
	}
	if transport.CheckRedirect(nil, nil) != nil {
		t.Fatal("caller-owned redirect callback was changed")
	}
}

func TestBatchIdentifierRange(t *testing.T) {
	for _, bad := range []string{"-7", "0", "2,,3", "1,abc", "9223372036854775808"} {
		if _, err := (AddMembersBatchData{MemberIDs: bad}).AcceptedIDs(); err == nil {
			t.Errorf("invalid ID accepted: %s", bad)
		}
	}
}

func TestDeliveryTransitionAfterOpen(t *testing.T) {
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"response":{"data":{"data":{"status":"7","statusname":"Opened","dateopened":"2026-12-25T09:00:00Z"},"log":[{"type":"DELIVERED"},{"type":"OPENED"}]}}}`)
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	status, err := c.WaitForDelivery(ctx, "seen", time.Millisecond)
	if err != nil || status.Data.Data.Status != 7 || len(status.Data.Log) != 2 {
		t.Fatal(err)
	}
}
func TestUnknownStatusDoesNotLookDelivered(t *testing.T) {
	c := mock(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"response":{"data":{}}}`) })
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	status, err := c.WaitForDelivery(ctx, "empty", time.Millisecond)
	if status != nil || err == nil {
		t.Fatal("missing status treated as delivery")
	}
}
func TestSendPreservesDeliveryPolicyByDefault(t *testing.T) {
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		var data map[string]any
		if err := json.Unmarshal(raw, &data); err != nil {
			t.Error(err)
		}
		if _, ok := data["headers"]; ok {
			t.Error("unexpected header overrides")
		}
		if _, ok := data["ignore_delivery_policy"]; ok {
			t.Error("unexpected delivery policy override")
		}
		if r.Header.Get("Authorization") != "Bearer private-credential" {
			t.Error("authentication missing")
		}
		io.WriteString(w, `{"response":{"data":{"transaction_id":"ok"}}}`)
	})
	got, err := c.SendMessage(context.Background(), &SendMessageParams{To: "test@example.org", FromEmail: "sender@example.org", Message: "abc"})
	if err != nil || got.Data.TransactionID != "ok" {
		t.Fatal(err)
	}
}

func TestPresenceFlagZeroDoesNotEnableSideEffects(t *testing.T) {
	c := mock(t, func(w http.ResponseWriter, r *http.Request) { t.Error("invalid option should fail before sending") })
	_, err := c.AddMember(context.Background(), 42, &AddMemberParams{Email: "subscriber@example.org", SendConfirm: Int(0)})
	if err == nil {
		t.Fatal("zero can activate a presence-based flag")
	}
	_, err = c.OptimizeImage(context.Background(), &OptimizeImageParams{Image: String("eA=="), Resize: Int(2)})
	if err == nil {
		t.Error("invalid binary switch")
	}
	for _, value := range []*int64{Int(0), Int(2)} {
		_, err = c.AddMember(context.Background(), 42, &AddMemberParams{
			Email: "subscriber@example.org", Merge0: value,
		})
		if err == nil {
			t.Error("merge_0 accepted a presence value other than 1")
		}
	}
}

func TestIndependentSubscriberPaging(t *testing.T) {
	var n atomic.Int32
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("limit") != "2" || q.Get("order") != "id asc" {
			t.Error("unstable page")
		}
		switch n.Add(1) {
		case 1:
			if q.Get("start") != "0" || q.Has("state") {
				t.Error("bad first page")
			}
			fmt.Fprint(w, `{"response":{"data":[{"id":"11","state":"active"},{"id":12,"state":"unconfirmed"}]}}`)
		case 2:
			if q.Get("start") != "2" || q.Has("state") {
				t.Error("bad offset")
			}
			fmt.Fprint(w, `{"response":{"data":[{"id":13,"state":"unconfirmed"}]}}`)
		case 3:
			if q.Get("state") != "unconfirmed" {
				t.Error("missing filter")
			}
			fmt.Fprint(w, `{"response":{"data":[{"id":12,"state":"unconfirmed"},{"id":13,"state":"unconfirmed"}]}}`)
		}
	})
	var rows []GetMembersDataItem
	for _, offset := range []int64{0, 2} {
		page, e := c.GetMembers(context.Background(), 42, &GetMembersParams{Start: Int(offset), Order: String("id asc"), Limit: Int(2)})
		if e != nil {
			t.Fatal(e)
		}
		rows = append(rows, page.Data...)
	}
	filtered, e := c.GetMembers(context.Background(), 42, &GetMembersParams{Order: String("id asc"), Limit: Int(2), State: String("unconfirmed")})
	if e != nil || len(rows) != 3 || rows[2].ID != 13 || len(filtered.Data) != 2 || filtered.Data[0].ID != 12 || filtered.Data[1].ID != 13 {
		t.Fatal("state and pagination are independent", e)
	}
}

func TestHTTP200ErrorIsNotAReceipt(t *testing.T) {
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"response":{"msg":{"err_code":"61","text":"access denied"},"data":null}}`)
	})
	_, err := c.SendMessage(context.Background(), &SendMessageParams{To: "test@example.org", FromEmail: "from@example.org", Message: "example"})
	var api *APIError
	if !errors.As(err, &api) || api.Code != 61 {
		t.Error("masked service error", err)
	}
}
