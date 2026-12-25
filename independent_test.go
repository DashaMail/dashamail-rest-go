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
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Derive the operation arguments from the compiled public signatures, without
// using the contract generator's request fixture or response decoder.
func fillAuditValue(t *testing.T, dest reflect.Value) {
	t.Helper()
	switch dest.Kind() {
	case reflect.Pointer:
		dest.Set(reflect.New(dest.Type().Elem()))
		fillAuditValue(t, dest.Elem())
	case reflect.String:
		dest.SetString("sdk-wire")
	case reflect.Int, reflect.Int64:
		dest.SetInt(1)
	case reflect.Interface:
		dest.Set(reflect.ValueOf("test"))
	case reflect.Slice:
		dest.Set(reflect.MakeSlice(dest.Type(), 1, 1))
		fillAuditValue(t, dest.Index(0))
	case reflect.Struct:
		for i := 0; i < dest.NumField(); i++ {
			member := dest.Type().Field(i)
			tag := member.Tag.Get("json")
			if tag == "-" || strings.Contains(tag, "omitempty") && !strings.HasPrefix(tag, "image,") {
				continue
			}
			fillAuditValue(t, dest.Field(i))
		}
	default:
		t.Fatalf("unhandled parameter kind %v", dest.Kind())
	}
}

// The server rejects every operation. This proves per-method propagation of
// typed errors without replaying a write. No generated contract helper is used.
func TestIndependentAPIRejections(t *testing.T) {
	raw, err := os.ReadFile("ENDPOINTS.md")
	if err != nil {
		t.Fatal(err)
	}
	routes := regexp.MustCompile("^\\| (GET|PUT|POST|DELETE|PATCH) \\| `([^`]+)` \\| `(\\w+)` \\|$")
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("Authorization") != "Bearer mock" || r.URL.Query().Has("api_key") {
			t.Error("wrong credential handling")
		}
		if r.Body != nil {
			io.Copy(io.Discard, r.Body)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Retry-After", "35")
		w.WriteHeader(429)
		io.WriteString(w, `{"error":{"code":"71","message":"limit","details":{"limit":"10"}}}`)
	}))
	defer server.Close()
	c := NewClient("mock", WithBaseURL(server.URL+"/v2"))
	for _, line := range strings.Split(string(raw), "\n") {
		row := routes.FindStringSubmatch(line)
		if row == nil {
			continue
		}
		name := row[3]
		fn := reflect.ValueOf(c).MethodByName(name)
		if !fn.IsValid() {
			t.Fatal("missing method", name)
		}
		args := []reflect.Value{reflect.ValueOf(context.Background())}
		for i := 1; i < fn.Type().NumIn(); i++ {
			val := reflect.New(fn.Type().In(i)).Elem()
			fillAuditValue(t, val)
			args = append(args, val)
		}
		before := hits.Load()
		result := fn.Call(args)
		err, ok := result[1].Interface().(error)
		var api *APIError
		if !ok || !result[0].IsNil() || !errors.As(err, &api) || api.StatusCode != 429 || api.Code != 71 || api.RetryAfter != 35*time.Second || hits.Load() != before+1 {
			t.Errorf("%s: wrong HTTP error or request count: %v", name, err)
		}
	}
	if hits.Load() != 177 {
		t.Errorf("want 177 distinct requests, got %d", hits.Load())
	}
}

func TestIndependentNoReceiptOnError(t *testing.T) {
	for _, code := range []int{400, 401, 403, 404, 409, 413, 422, 429, 500, 502, 503, 504} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			c := mock(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(code)
				fmt.Fprint(w, `{"response":{"msg":{"err_code":61,"text":"blocked"},"data":{"transaction_id":"ignored"}}}`)
			})
			got, err := c.SendMessage(context.Background(), &SendMessageParams{To: "user@example.org", FromEmail: "sender@example.org", Message: "example"})
			var api *APIError
			if got != nil || !errors.As(err, &api) || api.StatusCode != code || api.Code != 61 {
				t.Error(err)
			}
		})
	}
}

func FuzzBatchNoPanic(f *testing.F) {
	for _, item := range []string{"1,2", "", ",", "9223372036854775808", "a,1", "25, 6", `[{"email":"subscriber@example.org","id":"23"}]`} {
		f.Add(item)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 32768 {
			t.Skip()
		}
		value := AddMembersBatchData{MemberIDs: s, Members: s}
		if ids, err := value.AcceptedIDs(); err == nil {
			for _, n := range ids {
				if n <= 0 {
					t.Fatal("invalid ID")
				}
			}
		}
		if members, err := value.AcceptedMembers(); err == nil && len(members) > 0 {
			if !json.Valid([]byte(s)) {
				t.Fatal("invalid JSON members")
			}
		}
	})
}

func FuzzEnvelopeNoPanic(f *testing.F) {
	for _, s := range []string{"", "null", "{}", `{"response":{"msg":{"err_code":62},"data":[]}}`, `{"error":{"code":3}}`, `{"response":{"data":{"id":"15"}}}`, `{"response":{"data":true}}`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 65536 {
			t.Skip()
		}
		b := []byte(s)
		if result, err := unpack[GetBalanceData](b, nil, 200, false); err == nil {
			if result == nil || !json.Valid(b) || string(result.Raw) != s {
				t.Error("response lost")
			}
		}
		if r, err := unpack[any](b, nil, 503, false); r != nil || err == nil {
			t.Fatal("server error treated as success")
		}
	})
}
