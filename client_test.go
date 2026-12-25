package dashamail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func mock(t *testing.T, handler http.HandlerFunc, opts ...Option) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return NewClient("private-credential", append(opts, WithBaseURL(server.URL+"/v2"))...)
}

func TestErrors(t *testing.T) {
	for _, test := range []struct {
		name, body string
		status     int
		code       int64
	}{
		{"missing permission", `{"error":{"code":62,"message":"private-credential","details":{"required_scope":"sites.read"}}}`, 403, 62},
		{"rate limit", `{"error":{"code":"71","message":"slow down"}}`, 429, 71},
		{"application", `{"response":{"msg":{"err_code":"4","text":"not found"}}}`, 200, 4},
		{"upstream", `bad gateway`, 502, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := mock(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Retry-After", "12")
				w.WriteHeader(test.status)
				io.WriteString(w, test.body)
			})
			_, err := c.GetBalance(context.Background())
			var api *APIError
			if !errors.As(err, &api) || api.StatusCode != test.status || api.Code != test.code || api.RetryAfter != 12*time.Second {
				t.Fatalf("incorrect API error: %v", err)
			}
			if strings.Contains(fmt.Sprintf("%v %+v %#v %v %v %#v", c, c, c, err, *c, *c), "private-credential") {
				t.Fatal("credential disclosure")
			}
		})
	}
}

func TestNumericAndBooleanVariants(t *testing.T) {
	var v struct {
		N     Integer
		Value Number
		Flag  Boolean
	}
	if err := json.Unmarshal([]byte(`{"N":"9007199254740993","Value":"0.75","Flag":"1"}`), &v); err != nil || v.N != 9007199254740993 || v.Value != 0.75 || !v.Flag {
		t.Fatal(v, err)
	}
	for _, s := range []string{`{"N":"no"}`, `{"Flag":2}`, `{"Value":"NaN"}`} {
		if json.Unmarshal([]byte(s), &v) == nil {
			t.Error("accepted invalid field", s)
		}
	}
}

func TestEnvelopeAndPagination(t *testing.T) {
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "limit=5&offset=0" {
			t.Error(r.URL.RawQuery)
		}
		io.WriteString(w, `{"meta":{"has_more":true},"response":{"data":[{"id":"42","name":"Список","new_field":100}],"msg":{"err_code":0,"text":"OK"}}}`)
	})
	got, err := c.GetLists(context.Background(), &GetListsParams{Limit: Int(5), Offset: Int(0)})
	if err != nil || len(got.Data) != 1 || got.Data[0].ID != 42 || got.Meta["has_more"] != true || !strings.Contains(string(got.Raw), "new_field") {
		t.Fatal(got, err)
	}
}

func TestInvalidSuccess(t *testing.T) {
	for _, raw := range []string{
		"",
		"null",
		"{}",
		`{"response":{"msg":{"err_code":0}}}`,
		`{"response":{"data":"not a balance"}}`,
		`{"response":{"msg":{"err_code":0},"data":null}}`,
		`{"response":{"msg":{"err_code":0},"data":false}}`,
		`{"response":{"msg":{"err_code":0},"data":{"ok":0}}}`,
	} {
		if _, err := unpack[GetBalanceData]([]byte(raw), nil, 200, false); err == nil {
			t.Error("invalid success response", raw)
		}
	}
}

func TestDeleteAcknowledgements(t *testing.T) {
	for _, s := range []string{"true", `{"deleted_members":"empty"}`, "false", `{"deleted":false}`, "null", "[]"} {
		_, err := unpack[Empty]([]byte(`{"response":{"data":`+s+`}}`), nil, 200, true)
		if (err == nil) != (s == "true" || strings.Contains(s, "deleted_members")) {
			t.Error(s, err)
		}
	}
}

func TestMixedBatch(t *testing.T) {
	raw := `{"response":{"data":{"member_ids":"1,2","members":"[{\"id\":\"1\",\"email\":\"one@example.org\"},{\"id\":2,\"email\":\"two@example.org\"}]","fake_count":"1","fake_emails":"bad-address"}}}`
	result, err := unpack[AddMembersBatchData]([]byte(raw), nil, 201, false)
	if err != nil {
		t.Fatal(err)
	}
	members, err := result.Data.AcceptedMembers()
	if err != nil || len(members) != 2 || members[0].ID != 1 || result.Data.FakeCount != 1 {
		t.Fatal(err)
	}
	ids, err := result.Data.AcceptedIDs()
	if err != nil || len(ids) != 2 || ids[1] != 2 {
		t.Fatal(err)
	}
}

func TestEscapedTransaction(t *testing.T) {
	id := "a/b ?#%+"
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != "/v2/transactional/messages/a%2Fb%20%3F%23%25+" || r.URL.Query().Get("transaction_id") != id {
			t.Error(r.URL)
		}
		io.WriteString(w, `{"response":{"data":{"data":{"status":"3","statusname":"Delivered"},"log":[{"type":"DELIVERED"}]}}}`)
	})
	result, err := c.CheckMessage(context.Background(), id)
	if err != nil || result.Data.Data.Status != 3 || len(result.Data.Log) != 1 {
		t.Fatal(err)
	}
}

func TestNoRedirectOrRetry(t *testing.T) {
	var calls atomic.Int32
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Location", "/v2/other")
		w.WriteHeader(307)
	})
	_, err := c.SendMessage(context.Background(), &SendMessageParams{To: "reader@example.org", FromEmail: "sender@example.org", Message: "test"})
	if err == nil || calls.Load() != 1 {
		t.Fatal("unexpected replay or redirect")
	}
}

type stalledTransport struct{ calls atomic.Int32 }

func (s *stalledTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	s.calls.Add(1)
	if req.Body != nil {
		defer req.Body.Close()
	}
	<-req.Context().Done()
	return nil, req.Context().Err()
}

func TestTimeoutDoesNotResend(t *testing.T) {
	transport := &stalledTransport{}
	c := NewClient("test-token", WithHTTPClient(&http.Client{Transport: transport, Timeout: 100 * time.Millisecond}))
	_, err := c.SendMessage(context.Background(), &SendMessageParams{To: "recipient@example.org", FromEmail: "sender@example.org", Message: "test"})
	var timeout interface{ Timeout() bool }
	if !errors.As(err, &timeout) || !timeout.Timeout() || transport.calls.Load() != 1 {
		t.Fatalf("want one timed-out POST, got %d attempts, error %v", transport.calls.Load(), err)
	}
}

func TestDeadlinePropagation(t *testing.T) {
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	c := mock(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected request") })
	if _, err := c.GetBalance(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c := mock(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected request") })
	if _, err := c.GetBalance(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestRequestValidation(t *testing.T) {
	ctx := context.Background()
	c := mock(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected request") })
	if _, err := c.CheckMessage(ctx, ".."); err == nil {
		t.Error("allowed traversal")
	}
	if _, err := c.AddMember(ctx, 1, &AddMemberParams{Email: "a@example.org", Merge: map[string]any{"api_key": "bad"}}); err == nil {
		t.Error("credential override")
	}
	if _, err := c.UpdateField(ctx, 1, 2, &UpdateFieldParams{MergeID: 3}); err == nil {
		t.Error("identifier override")
	}
	if _, err := c.SendMessage(ctx, nil); err == nil {
		t.Error("empty message")
	}
	if _, err := NewClient("test", WithBaseURL("http://example.org")).GetBalance(ctx); err == nil {
		t.Fatal("accepted plain HTTP")
	}
	if _, err := NewClient("").GetBalance(ctx); err == nil {
		t.Fatal("accepted blank key")
	}
}

func TestUploadAndBinary(t *testing.T) {
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("response") != "binary" {
			t.Error("binary mode missing")
		}
		if err := r.ParseMultipartForm(1024); err != nil {
			t.Error(err)
			return
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			return
		}
		defer file.Close()
		buf, _ := io.ReadAll(file)
		if string(buf) != "source" || r.FormValue("resize") != "0" {
			t.Error("bad multipart")
		}
		w.Header().Set("Content-Type", "IMAGE/PNG")
		io.WriteString(w, "output")
	})
	img, err := c.OptimizeMultipartBinary(context.Background(), "test.png", "image/png", strings.NewReader("source"), &OptimizeImageParams{Resize: Int(0)})
	if err != nil || string(img.Bytes) != "output" {
		t.Fatal(err)
	}
}

func TestBinaryError(t *testing.T) {
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(422)
		io.WriteString(w, `{"error":{"code":1,"message":"invalid"}}`)
	})
	_, err := c.OptimizeImageBinary(context.Background(), &OptimizeImageParams{Image: String("eA==")})
	var api *APIError
	if !errors.As(err, &api) || api.Code != 1 {
		t.Fatal(err)
	}
}

func TestClientConcurrent(t *testing.T) {
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"response":{"data":{"members":"5"}}}`)
	})
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := c.GetBalance(context.Background())
			if err != nil || r.Data.Members != 5 {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
}

func TestResponseSizeBound(t *testing.T) {
	c := mock(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, strings.Repeat("x", 257)) }, WithResponseLimit(256))
	if _, err := c.GetBalance(context.Background()); err == nil || !strings.Contains(err.Error(), "large") {
		t.Fatal(err)
	}
}

func TestInvalidRateLimit(t *testing.T) {
	if retryAfter("-5") != 0 || retryAfter("bogus") != 0 {
		t.Fatal("invalid Retry-After")
	}
	future := time.Now().UTC().Add(time.Minute).Format(http.TimeFormat)
	if d := retryAfter(future); d <= 0 || d > time.Minute {
		t.Fatal(d)
	}
}

func TestPlainTextOnly(t *testing.T) {
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body["plain_text"] != "Hello" || body["to"] != "recipient@example.org" {
			t.Error("wrong request")
		}
		w.WriteHeader(201)
		io.WriteString(w, `{"response":{"data":{"transaction_id":"ok"}}}`)
	})
	receipt, err := c.SendMessage(context.Background(), &SendMessageParams{To: "recipient@example.org", FromEmail: "sender@example.org", PlainText: String("Hello")})
	if err != nil || receipt.Data.TransactionID != "ok" {
		t.Fatal(err)
	}
}

func TestDynamicMergeAndLargeID(t *testing.T) {
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil || !strings.Contains(string(raw), `"merge_23":"Иван"`) || r.URL.Path != "/v2/lists/9007199254740993/members" {
			t.Error("wire values lost")
		}
		io.WriteString(w, `{"response":{"data":{"member_id":"9007199254740993"}}}`)
	})
	result, err := c.AddMember(context.Background(), 9007199254740993, &AddMemberParams{Email: "reader@example.org", Merge: map[string]any{"merge_23": "Иван"}})
	if err != nil || result.Data.MemberID != 9007199254740993 {
		t.Fatal(err)
	}
}

func TestSuccessWithPartialBatchFailures(t *testing.T) {
	body, err := JSONText([]map[string]string{{"email": "good@example.org"}, {"email": "invalid"}})
	if err != nil {
		t.Fatal(err)
	}
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Batch string `json:"batch"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.Batch != body {
			t.Error("batch should be a JSON string")
		}
		w.WriteHeader(201)
		io.WriteString(w, `{"response":{"data":{"member_ids":"42","fake_count":1,"fake_emails":"invalid"}}}`)
	})
	got, err := c.AddMembersBatch(context.Background(), 23, &AddMembersBatchParams{Batch: body})
	if err != nil || got.Data.MemberIDs != "42" || got.Data.FakeCount != 1 {
		t.Fatal(err)
	}
}

func TestMalformedAcceptedMembers(t *testing.T) {
	if _, err := (AddMembersBatchData{MemberIDs: "1,no"}).AcceptedIDs(); err == nil {
		t.Fatal("expected invalid ID")
	}
	if _, err := (AddMembersBatchData{Members: "{"}).AcceptedMembers(); err == nil {
		t.Fatal("expected malformed members error")
	}
}

func TestJSONImage(t *testing.T) {
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"response":{"data":{"image":"data:image/png;base64,ZW1haWw=","width":"140"}}}`)
	})
	got, err := c.OptimizeImage(context.Background(), &OptimizeImageParams{Image: String("eA==")})
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := got.Data.DecodeImage()
	if err != nil || string(decoded) != "email" || got.Data.Width != 140 {
		t.Fatal(err)
	}
}
