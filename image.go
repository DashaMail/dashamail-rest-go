package dashamail

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
)

// BinaryImage includes the transformed bytes and original optimization headers.
type BinaryImage struct {
	Bytes       []byte
	ContentType string
	Header      http.Header
}

// DecodeImage decodes a JSON image payload, accepting a data URI or plain base64.
func (d OptimizeImageData) DecodeImage() ([]byte, error) {
	encoded := d.Image
	if strings.HasPrefix(encoded, "data:") {
		_, s, ok := strings.Cut(encoded, ",")
		if !ok {
			return nil, errors.New("dashamail: invalid image URI")
		}
		encoded = s
	}
	if encoded == "" {
		return nil, invalidParam("image")
	}
	return base64.StdEncoding.DecodeString(encoded)
}

func upload(filename, mediaType string, file io.Reader, opts *OptimizeImageParams) (payload, error) {
	if file == nil || filename == "" || strings.ContainsAny(filename, "\r\n") {
		return payload{}, invalidParam("file")
	}
	contentType, _, err := mime.ParseMediaType(mediaType)
	if err != nil || !strings.HasPrefix(contentType, "image/") {
		return payload{}, invalidParam("media type")
	}
	if opts == nil {
		opts = &OptimizeImageParams{}
	}
	if err := validateOptimizeImageParams(opts); err != nil {
		return payload{}, err
	}
	if opts.Image != nil {
		return payload{}, errors.New("dashamail: use a file or a base64 image, not both")
	}
	var b bytes.Buffer
	writer := multipart.NewWriter(&b)
	part, err := writer.CreatePart(textproto.MIMEHeader{"Content-Disposition": {mime.FormatMediaType("form-data", map[string]string{"name": "file", "filename": filename})}, "Content-Type": {contentType}})
	if err != nil {
		return payload{}, err
	}
	size, err := io.Copy(part, file)
	if err != nil {
		return payload{}, err
	}
	if size == 0 {
		return payload{}, invalidParam("file")
	}
	for key, val := range map[string]*int64{"resize": opts.Resize, "max_width": opts.MaxWidth, "lossy": opts.Lossy} {
		if val != nil {
			if err := writer.WriteField(key, strconv.FormatInt(*val, 10)); err != nil {
				return payload{}, err
			}
		}
	}
	if err := writer.Close(); err != nil {
		return payload{}, err
	}
	return payload{writer.FormDataContentType(), &b}, nil
}

func validateOptimizeImageParams(params *OptimizeImageParams) error {
	if params == nil {
		return nil
	}
	if params.Resize != nil && *params.Resize != 0 && *params.Resize != 1 {
		return invalidParam("resize must be 0 or 1")
	}
	if params.Lossy != nil && *params.Lossy != 0 && *params.Lossy != 1 {
		return invalidParam("lossy must be 0 or 1")
	}
	return nil
}

// OptimizeMultipart uploads a file and returns JSON metadata.
func (c *Client) OptimizeMultipart(ctx context.Context, filename, mediaType string, file io.Reader, opts *OptimizeImageParams) (*Response[OptimizeImageData], error) {
	p, err := upload(filename, mediaType, file, opts)
	if err != nil {
		return nil, err
	}
	return decode[OptimizeImageData](c, ctx, "POST", "/images/optimize", nil, p, false)
}

// OptimizeMultipartBinary uploads an image file and returns optimized image bytes.
func (c *Client) OptimizeMultipartBinary(ctx context.Context, filename, mediaType string, file io.Reader, opts *OptimizeImageParams) (*BinaryImage, error) {
	p, err := upload(filename, mediaType, file, opts)
	if err != nil {
		return nil, err
	}
	return c.binary(ctx, p)
}

// OptimizeImageBinary sends a base64 request and returns optimized image bytes.
func (c *Client) OptimizeImageBinary(ctx context.Context, params *OptimizeImageParams) (*BinaryImage, error) {
	if err := validateOptimizeImageParams(params); err != nil {
		return nil, err
	}
	if params == nil || params.Image == nil || *params.Image == "" {
		return nil, invalidParam("image")
	}
	p, err := jsonBody(params)
	if err != nil {
		return nil, err
	}
	return c.binary(ctx, p)
}

func (c *Client) binary(ctx context.Context, p payload) (*BinaryImage, error) {
	raw, h, code, err := c.send(ctx, "POST", "/images/optimize", url.Values{"response": {"binary"}}, p, true)
	if err != nil {
		return nil, err
	}
	kind, _, _ := mime.ParseMediaType(h.Get("Content-Type"))
	if code >= 200 && code < 300 && len(raw) > 0 && strings.HasPrefix(kind, "image/") {
		return &BinaryImage{raw, kind, h}, nil
	}
	if _, err := unpack[any](raw, h, code, false); err != nil {
		return nil, c.sanitize(err)
	}
	return nil, fmt.Errorf("dashamail: expected image, got %q", kind)
}
