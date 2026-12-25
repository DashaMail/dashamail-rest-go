package dashamail

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

func TestImportMembersMultipartUsesImportFileField(t *testing.T) {
	var calls atomic.Int32
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "POST" || r.URL.Path != "/v2/lists/9/members/import" {
			t.Errorf("unexpected route: %s %s", r.Method, r.URL.Path)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Error(err)
			return
		}
		file, header, err := r.FormFile("import-file")
		if err != nil {
			t.Error(err)
			return
		}
		defer file.Close()
		contents, _ := io.ReadAll(file)
		if header.Filename != "subscribers.csv" || string(contents) != "email\na@example.org\n" {
			t.Errorf("unexpected import file: %q, %q", header.Filename, contents)
		}
		if r.FormValue("email") != "0" || r.FormValue("type") != "csv" || r.FormValue("update") != "1" || r.FormValue("merge_1") != "Name" {
			t.Errorf("unexpected form fields: %v", r.MultipartForm.Value)
		}
		w.WriteHeader(http.StatusAccepted)
		io.WriteString(w, `{"response":{"msg":{"err_code":0},"data":{"task_id":42}}}`)
	})
	params := &ImportMembersParams{Email: 0, Type: "csv", Update: Int(1), Merge: map[string]any{"merge_1": "Name"}}
	result, err := c.ImportMembersMultipart(context.Background(), 9, "subscribers.csv", strings.NewReader("email\na@example.org\n"), params)
	if err != nil || result.Data.TaskID != 42 {
		t.Fatalf("import result: %#v, %v", result, err)
	}
	if _, err := c.ImportMembersMultipart(context.Background(), 9, "empty.csv", strings.NewReader(""), params); err == nil {
		t.Error("accepted an empty upload")
	}
	withURL := *params
	withURL.File = String("https://example.org/import.csv")
	if _, err := c.ImportMembersMultipart(context.Background(), 9, "subscribers.csv", strings.NewReader("x"), &withURL); err == nil {
		t.Error("accepted local upload together with a file URL")
	}
	if calls.Load() != 1 {
		t.Errorf("expected one HTTP import, got %d", calls.Load())
	}
}
