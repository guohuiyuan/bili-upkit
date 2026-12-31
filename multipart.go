package upkit

import (
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"net/textproto"
	"strings"
)

func (c *Client) uploadPart(ctx context.Context, r request, fields map[string]string, name, contentType string, content []byte, out any) error {
	h, err := c.headers(r.base, r.path, true, false)
	if err != nil {
		return err
	}
	var data bytes.Buffer
	w := multipart.NewWriter(&data)
	for key, val := range fields {
		if err = w.WriteField(key, val); err != nil {
			return err
		}
	}
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="%s"`, strings.NewReplacer("\\", "_", "\"", "_", "\r", "_", "\n", "_").Replace(name)))
	header.Set("Content-Type", contentType)
	part, err := w.CreatePart(header)
	if err != nil {
		return err
	}
	if _, err = part.Write(content); err != nil {
		return err
	}
	if err = w.Close(); err != nil {
		return err
	}
	h.Set("Content-Type", w.FormDataContentType())
	raw, _, err := c.send(ctx, "POST", r.base+r.path, r.query, data.Bytes(), h)
	if err != nil {
		return err
	}
	return c.decode(r, raw, out)
}
