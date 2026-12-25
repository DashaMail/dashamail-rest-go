package dashamail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// This test suite deliberately reports only operation names, numeric outcomes and counts.
func auditClient(t *testing.T, mode string) (context.Context, *Client) {
	t.Helper()
	if os.Getenv("DASHAMAIL_AUDIT") != mode {
		t.Skip("opt-in external REST v2 probe")
	}
	key := os.Getenv("DASHAMAIL_API_KEY")
	if key == "" {
		t.Fatal("missing API key")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)
	return ctx, NewClient(key)
}
func auditErr(t *testing.T, label string, err error) bool {
	t.Helper()
	if err == nil {
		t.Logf("%s OK", label)
		return true
	}
	var api *APIError
	if errors.As(err, &api) {
		t.Errorf("%s HTTP %d code %d", label, api.StatusCode, api.Code)
		return false
	}
	var bad *json.UnmarshalTypeError
	if errors.As(err, &bad) {
		t.Errorf("%s: wire type %s, expected %s at %s.%s", label, bad.Value, bad.Type, bad.Struct, bad.Field)
		return false
	}
	if strings.HasPrefix(err.Error(), "dashamail:") {
		t.Errorf("%s: SDK error %T", label, err)
	} else {
		t.Errorf("%s failure %T, deadline=%v", label, err, errors.Is(err, context.DeadlineExceeded))
	}
	return false
}

func TestAuditLifecycle(t *testing.T) {
	ctx, c := auditClient(t, "lifecycle")
	if os.Getenv("DASHAMAIL_TEST_MUTATIONS") != "1" {
		t.Skip("requires explicit authorization to modify an isolated test list")
	}
	domain := strings.TrimSpace(os.Getenv("DASHAMAIL_TEST_DOMAIN"))
	if !regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]*\.[a-zA-Z]{2,}$`).MatchString(domain) {
		t.Fatal("set DASHAMAIL_TEST_DOMAIN to a controlled domain")
	}
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	name := "Go SDK audit " + suffix
	updated := name + " edit"
	created, err := c.CreateList(ctx, &CreateListParams{Name: name})
	if !auditErr(t, "create isolated list", err) {
		return
	}
	id := int64(created.Data.ListID)
	if id <= 0 {
		t.Fatal("missing temporary list ID")
	}
	current, err := c.GetList(ctx, id, nil)
	if !auditErr(t, "read list", err) || len(current.Data) != 1 || current.Data[0].Name != name || int64(current.Data[0].ID) != id {
		t.Fatal("ownership check failed")
	}
	defer func() {
		clean, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		_, e := c.DeleteList(clean, id)
		if !auditErr(t, "cleanup list", e) {
			return
		}
		r, e := c.GetList(clean, id, nil)
		var api *APIError
		if errors.As(e, &api) && api.StatusCode == 404 && api.Code == 4 || e == nil && len(r.Data) == 0 {
			t.Log("list removal verified")
			return
		}
		if e != nil {
			auditErr(t, "verify deletion", e)
		} else {
			t.Error("list remains")
		}
	}()
	_, err = c.UpdateList(ctx, id, &UpdateListParams{Name: String(updated)})
	auditErr(t, "update list", err)
	current, err = c.GetList(ctx, id, nil)
	if !auditErr(t, "reread list", err) || len(current.Data) != 1 || current.Data[0].Name != updated {
		t.Fatal("update not confirmed")
	}
	addr := func(label string) string { return "go-audit-" + label + "-" + suffix + "@" + strings.ToLower(domain) }
	a, b, d := addr("single"), addr("first"), addr("second")
	added, err := c.AddMember(ctx, id, &AddMemberParams{Email: a, State: String("unconfirmed"), NoCheck: Int(1), Merge: map[string]any{"merge_1": "SDK"}})
	if !auditErr(t, "add unconfirmed member", err) || added.Data.MemberID <= 0 {
		t.Fatal("missing member")
	}
	member, err := c.GetMember(ctx, id, a)
	if !auditErr(t, "get member", err) || len(member.Data) != 1 || member.Data[0].ID != added.Data.MemberID || !strings.EqualFold(member.Data[0].Email, a) {
		t.Fatal("subscriber mismatch")
	}
	matched, e := c.FindMember(ctx, &FindMemberParams{Email: a})
	if !auditErr(t, "find isolated address in membership index", e) {
		return
	}
	if len(matched.Data) == 0 {
		t.Error("membership index is empty")
	}
	batch, err := JSONText([]map[string]string{{"email": b, "state": "unconfirmed"}, {"email": d, "state": "unconfirmed"}, {"email": "not-an-email", "state": "unconfirmed"}})
	if err != nil {
		t.Fatal(err)
	}
	bulk, err := c.AddMembersBatch(ctx, id, &AddMembersBatchParams{Batch: batch, NoCheck: Int(1)})
	if !auditErr(t, "mixed batch", err) {
		return
	}
	ids, err := bulk.Data.AcceptedIDs()
	if !auditErr(t, "accepted identifiers", err) {
		return
	}
	t.Logf("accepted=%d, rejected=%d", len(ids), bulk.Data.FakeCount+bulk.Data.BouncedCount+bulk.Data.UnsubscribedCount)
	if len(ids) != 2 || ids[0] <= 0 || ids[1] <= 0 || ids[0] == ids[1] || bulk.Data.FakeCount+bulk.Data.BouncedCount+bulk.Data.UnsubscribedCount < 1 {
		t.Error("partial batch result not confirmed")
	}
	all, err := c.GetMembers(ctx, id, &GetMembersParams{Limit: Int(10), Order: String("id asc")})
	if !auditErr(t, "member inventory", err) {
		return
	}
	t.Logf("inventory: %d", len(all.Data))
	pending := map[string]bool{}
	for _, v := range all.Data {
		if v.State == "unconfirmed" {
			pending[v.Email] = true
		}
	}
	onlyPending, err := c.GetMembers(ctx, id, &GetMembersParams{Limit: Int(10), State: String("unconfirmed")})
	if !auditErr(t, "independent status filter", err) {
		return
	}
	t.Logf("pending inventory=%d filtered=%d", len(pending), len(onlyPending.Data))
	if len(pending) != len(onlyPending.Data) {
		t.Error("wrong filter count")
	}
	for _, record := range onlyPending.Data {
		if !pending[record.Email] {
			t.Error("non-pending address returned by filter")
		}
	}
	actual := map[string]bool{}
	for start := int64(0); start <= 2; start += 2 {
		page, err := c.GetMembers(ctx, id, &GetMembersParams{Start: Int(start), Limit: Int(2), Order: String("id asc")})
		if !auditErr(t, "member page", err) {
			return
		}
		t.Logf("offset=%d, rows=%d", start, len(page.Data))
		for _, item := range page.Data {
			if actual[strings.ToLower(item.Email)] {
				t.Error("duplicate across pages")
			}
			actual[strings.ToLower(item.Email)] = true
		}
	}
	if !actual[a] || !actual[b] || !actual[d] || len(actual) != 3 {
		t.Errorf("expected three synthetic members, got %d", len(actual))
	}
	filters, _ := JSONText(map[string]any{"match": "all", "c": []map[string]string{{"field": "email", "op": "contains", "value": suffix}}})
	seg, err := c.CreateSegment(ctx, &CreateSegmentParams{ListID: id, Name: name + " segment", Esegment: filters})
	if !auditErr(t, "create segment", err) {
		return
	}
	sid := int64(seg.Data.SegmentID)
	if sid <= 0 {
		t.Fatal("invalid created segment id")
	}
	defer func() {
		clean, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		_, e := c.DeleteSegment(clean, sid)
		if !auditErr(t, "cleanup segment", e) {
			return
		}
		resp, e := c.GetSegment(clean, sid)
		var api *APIError
		if errors.As(e, &api) && api.StatusCode == 404 && api.Code == 4 || e == nil && len(resp.Data) == 0 {
			t.Log("segment removal verified")
			return
		}
		if e != nil {
			auditErr(t, "segment recheck", e)
		} else {
			t.Error("segment remains")
		}
	}()
	item, err := c.GetSegment(ctx, sid)
	if !auditErr(t, "read segment", err) || len(item.Data) != 1 || int64(item.Data[0].ListID) != id {
		t.Error("segment association mismatch")
	}
}

func TestAuditImages(t *testing.T) {
	ctx, c := auditClient(t, "images")
	const png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jR7sAAAAASUVORK5CYII="
	result, e := c.OptimizeImage(ctx, &OptimizeImageParams{Image: String(png)})
	if !auditErr(t, "optimize base64", e) {
		return
	}
	b, e := result.Data.DecodeImage()
	if !auditErr(t, "decode image", e) || !strings.HasPrefix(string(b), "\x89PNG\r\n\x1a\n") {
		t.Fatal("expected PNG")
	}
	img, e := c.OptimizeMultipartBinary(ctx, "audit.png", "image/png", strings.NewReader(string(b)), nil)
	if !auditErr(t, "optimize multipart", e) || !strings.HasPrefix(string(img.Bytes), "\x89PNG\r\n\x1a\n") {
		t.Fatal("invalid binary image")
	}
}

func TestAuditReadMore(t *testing.T) {
	ctx, c := auditClient(t, "readmore")
	_, err := c.GetWebhooks(ctx, nil)
	auditErr(t, "webhooks", err)
	_, err = c.GetTrWebhooks(ctx, nil)
	auditErr(t, "transactional webhooks", err)
	_, err = c.GetSavedTemplates(ctx, nil)
	auditErr(t, "saved templates", err)
	_, err = c.AutomationEvents(ctx)
	auditErr(t, "automation events", err)
	_, err = c.ListDomains(ctx)
	auditErr(t, "inbound domains", err)
	_, err = c.ListRoutes(ctx)
	auditErr(t, "inbound routes", err)
	_, err = c.GetStats(ctx, nil)
	auditErr(t, "transactional stats", err)
	_, err = c.GetSegments(ctx, &GetSegmentsParams{Limit: Int(3)})
	auditErr(t, "segments with limit", err)
	_, err = c.GetLists(ctx, &GetListsParams{Limit: Int(2), Offset: Int(0)})
	auditErr(t, "address lists with offset=0", err)
	_, err = c.GetCampaigns(ctx, &GetCampaignsParams{Limit: Int(10)})
	auditErr(t, "campaigns with limit", err)
	if os.Getenv("DASHAMAIL_REPORTS") == "1" {
		sent, e := c.GetCampaigns(ctx, &GetCampaignsParams{Limit: Int(25), Status: String("sent")})
		if !auditErr(t, "sent campaigns for a report", e) {
			return
		}
		if len(sent.Data) == 0 || sent.Data[0].ID <= 0 {
			t.Fatal("requires a sent campaign")
		}
		_, e = c.ReportSummary(ctx, int64(sent.Data[0].ID), &ReportSummaryParams{Fast: Int(1)})
		auditErr(t, "summary for a sent campaign", e)
	}
}

// TestAuditReceipt reads an existing message. It never submits a send or marks a message as opened.
func TestAuditReceipt(t *testing.T) {
	ctx, c := auditClient(t, "receipt")
	id := os.Getenv("DASHAMAIL_TRANSACTION_ID")
	mid := os.Getenv("DASHAMAIL_MESSAGE_ID")
	recipient := os.Getenv("DASHAMAIL_TEST_TO")
	if id == "" || mid == "" || recipient == "" {
		t.Fatal("requires transaction, original message and recipient")
	}
	result, err := c.WaitForDelivery(ctx, id, 5*time.Second)
	if !auditErr(t, "status by transaction", err) {
		return
	}
	status := result.Data.Data
	if !strings.EqualFold(status.To, recipient) {
		t.Fatal("recipient does not match")
	}
	t.Logf("matching transaction: status=%d; history entries=%d", status.Status, len(result.Data.Log))
	events, err := c.GetLog(ctx, &GetLogParams{MessageID: &mid, Limit: Int(25)})
	if !auditErr(t, "read exact message from event journal", err) {
		return
	}
	var sent, delivered bool
	for _, ev := range events.Data {
		if ev.MessageID != mid || !strings.EqualFold(ev.Email, recipient) {
			continue
		}
		switch strings.ToUpper(ev.EventType) {
		case "SENT":
			sent = true
		case "DELIVERED":
			delivered = true
		}
	}
	if !sent || !delivered {
		t.Fatal("journal must show both SENT and DELIVERED for this message and address")
	}
	t.Log("verified sent + delivered, transaction and journal recipient matched")
}

func TestAuditSites(t *testing.T) {
	ctx, c := auditClient(t, "sites")
	s, err := c.SitesList(ctx)
	if !auditErr(t, "sites", err) {
		return
	}
	_, err = c.SitesPlan(ctx)
	auditErr(t, "sites plan", err)
	if len(s.Data) == 0 {
		t.Fatal("site required")
	}
	found := 0
	for i, site := range s.Data {
		if i >= 3 {
			break
		}
		id := int64(site.ID)
		if id <= 0 {
			t.Fatal("missing site ID")
		}
		if i == 0 {
			_, err = c.SiteGet(ctx, id)
			auditErr(t, "site", err)
			_, err = c.SiteFields(ctx, id)
			auditErr(t, "fields", err)
			_, err = c.SiteWidgets(ctx, id, nil)
			auditErr(t, "widgets", err)
			_, err = c.SiteStatsWidgets(ctx, id, nil)
			auditErr(t, "widget stats", err)
			_, err = c.SiteTests(ctx, id)
			auditErr(t, "AB tests", err)
			_, err = c.SiteTestsStats(ctx, id)
			auditErr(t, "AB stats", err)
		}
		_, err = c.SiteFunnel(ctx, id)
		auditErr(t, fmt.Sprintf("site #%d funnel", i+1), err)
		_, err = c.SiteStats(ctx, id, nil)
		var api *APIError
		if errors.As(err, &api) && api.StatusCode == 404 && api.Code == 4 {
			t.Logf("site #%d statistics: HTTP 404 code 4", i+1)
			continue
		}
		if auditErr(t, "site statistics", err) {
			found++
		}
	}
	if found == 0 {
		t.Fatal("no successful site stats")
	}
}

func TestAuditScope(t *testing.T) {
	ctx, c := auditClient(t, "scope")
	_, err := c.SitesList(ctx)
	var api *APIError
	if !errors.As(err, &api) || api.StatusCode != 403 || api.Code != 62 {
		t.Fatalf("expected the restricted test key to lack sites.read, got %T", err)
	}
	t.Log("verified HTTP 403 / code 62 on a key without sites.read")
}
