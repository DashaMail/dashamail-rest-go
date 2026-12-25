package dashamail

import (
	"context"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strings"
)

// CSVResponse contains a raw CSV table returned instead of a JSON envelope.
type CSVResponse struct {
	CSV         []byte
	ContentType string
	Header      http.Header
}

func (c *Client) csv(ctx context.Context, path string, q url.Values) (*CSVResponse, error) {
	raw, h, status, err := c.sendAccept(ctx, "GET", path, q, payload{}, "text/csv")
	if err != nil {
		return nil, err
	}
	kind, _, _ := mime.ParseMediaType(h.Get("Content-Type"))
	if status >= 200 && status < 300 && strings.EqualFold(kind, "text/csv") {
		return &CSVResponse{CSV: raw, ContentType: kind, Header: h}, nil
	}
	if _, err := unpack[any](raw, h, status, false); err != nil {
		return nil, c.sanitize(err)
	}
	return nil, fmt.Errorf("dashamail: expected CSV, got %q", kind)
}

// SiteLeadsCSV exports all site leads as a text/csv table.
func (c *Client) SiteLeadsCSV(ctx context.Context, pathSiteID int64, params *SiteLeadsParams) (*CSVResponse, error) {
	seg, err := segment(pathSiteID)
	if err != nil {
		return nil, err
	}
	if params == nil {
		params = &SiteLeadsParams{}
	}
	input := *params
	input.Format = String("csv")
	fields, err := object(&input, nil)
	if err != nil {
		return nil, err
	}
	return c.csv(ctx, "/sites/"+seg+"/leads", queryValues(fields))
}

// SiteVisitorsCSV exports all site visitors as a text/csv table.
func (c *Client) SiteVisitorsCSV(ctx context.Context, pathSiteID int64, params *SiteVisitorsParams) (*CSVResponse, error) {
	seg, err := segment(pathSiteID)
	if err != nil {
		return nil, err
	}
	if params == nil {
		params = &SiteVisitorsParams{}
	}
	input := *params
	input.Format = String("csv")
	fields, err := object(&input, nil)
	if err != nil {
		return nil, err
	}
	return c.csv(ctx, "/sites/"+seg+"/visitors", queryValues(fields))
}
