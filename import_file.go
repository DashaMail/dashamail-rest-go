package dashamail

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"strconv"
	"strings"
)

// ImportMembersMultipart uploads a local file as the docs' multipart import-file field.
func (c *Client) ImportMembersMultipart(ctx context.Context, pathListID int64, filename string, file io.Reader, params *ImportMembersParams) (*Response[ImportMembersData], error) {
	if file == nil || filename == "" || strings.ContainsAny(filename, "\r\n") {
		return nil, invalidParam("file")
	}
	if params == nil {
		params = &ImportMembersParams{}
	}
	if params.Type == "" {
		return nil, invalidParam("type")
	}
	if params.Update != nil && *params.Update != 1 {
		return nil, invalidParam("update must be 1 or omitted")
	}
	if params.SendConfirm != nil && *params.SendConfirm != 1 {
		return nil, invalidParam("send_confirm must be 1 or omitted")
	}
	if params.File != nil || params.Content != nil {
		return nil, fmt.Errorf("dashamail: use either a local file or file/content in ImportMembers")
	}
	seg, err := segment(pathListID)
	if err != nil {
		return nil, err
	}
	fields, err := object(params, params.Merge)
	if err != nil {
		return nil, err
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for key, value := range fields {
		if err := writer.WriteField(key, multipartValue(value)); err != nil {
			return nil, err
		}
	}
	part, err := writer.CreateFormFile("import-file", filename)
	if err != nil {
		return nil, err
	}
	size, err := io.Copy(part, file)
	if err != nil {
		return nil, err
	}
	if size == 0 {
		return nil, invalidParam("file")
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	p := payload{writer.FormDataContentType(), &body}
	return decode[ImportMembersData](c, ctx, "POST", "/lists/"+seg+"/members/import", nil, p, false)
}

func multipartValue(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	case bool:
		return strconv.FormatBool(v)
	case nil:
		return ""
	default:
		if encoded, err := json.Marshal(v); err == nil {
			return string(encoded)
		}
		return fmt.Sprint(v)
	}
}
