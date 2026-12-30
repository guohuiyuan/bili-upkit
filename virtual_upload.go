package upkit

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"io"
	"mime/multipart"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	portalFiles     = "/mall-merchant-portal/file/"
	bossFiles       = portalFiles + "boss/"
	merchantItems   = "/mall-merchant-items/"
	partBytes       = 5 << 20
	maxVirtualBytes = 5 << 30
)

// DeliveryFile is a private merchant attachment. Keep IDs out of public logs.
type DeliveryFile struct {
	FileID         string `json:"fileId"`
	Name           string `json:"fileName"`
	Extension      string `json:"fileContentType"`
	Size           string `json:"fileSize"`
	Bytes          int64  `json:"rawFileSize"`
	DownloadStatus int    `json:"downloadStatus"`
	Duration       int    `json:"duration"`
	Thumbnail      string `json:"fileThumbnail"`
	Cover          string `json:"cover"`
	Description    string `json:"description"`
}

func (s ShopService) uploadPart(ctx context.Context, path string, fields map[string]string, name, contentType string, content []byte, out any) error {
	h, err := s.c.headers(merchant, path, true, false)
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
	raw, _, err := s.c.send(ctx, "POST", merchant+path, nil, data.Bytes(), h)
	if err != nil {
		return err
	}
	return s.c.decode(request{base: merchant, path: path}, raw, out)
}

func fileSizeLabel(n int64) string {
	switch {
	case n >= 1<<30:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/(1<<30)), ".0") + "G"
	case n >= 1<<20:
		return number((n+(1<<19))>>20) + "M"
	case n >= 1024:
		return number((n+512)/1024) + "K"
	default:
		return number(n) + "B"
	}
}
func deliveryMetadata(file string) (DeliveryFile, error) {
	info, err := os.Stat(file)
	if err != nil {
		return DeliveryFile{}, err
	}
	name := filepath.Base(file)
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxVirtualBytes || stem == "" || len(ext) < 2 || utf8.RuneCountInString(stem) > 50 || strings.ContainsAny(name, "\r\n") {
		return DeliveryFile{}, invalid("attachment file, extension, length or size")
	}
	return DeliveryFile{Name: name, Extension: ext, Size: fileSizeLabel(info.Size()), Bytes: info.Size(), DownloadStatus: 1}, nil
}

// UploadDeliveryFile uploads a private, downloadable file. No product is created.
func (s ShopService) UploadDeliveryFile(ctx context.Context, file string, progress func(sent, total int64)) (*DeliveryFile, error) {
	info, err := s.Info(ctx)
	if err != nil {
		return nil, err
	}
	if info == nil || info.MerchantID <= 0 {
		return nil, ErrResponse
	}
	return s.uploadDelivery(ctx, info.MerchantID, file, progress)
}
func (s ShopService) uploadDelivery(ctx context.Context, merchantID int64, file string, progress func(sent, total int64)) (*DeliveryFile, error) {
	meta, err := deliveryMetadata(file)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	init := map[string]any{"fileName": meta.Name, "folderName": number(merchantID), "bucketType": 3}
	var ticket struct {
		Key string `json:"bossKey"`
		ID  string `json:"uploadID"`
	}
	if err = s.c.call(ctx, request{base: merchant, path: bossFiles + "upload-id/create", body: init, write: true}, &ticket); err != nil {
		return nil, err
	}
	if ticket.Key == "" {
		return nil, fmt.Errorf("%w: missing bossKey", ErrResponse)
	}
	fields := map[string]string{"bucketType": "3", "bossKey": ticket.Key}
	var result struct {
		Key string `json:"bossKey"`
	}
	buf := make([]byte, min(meta.Bytes, partBytes))
	if meta.Bytes <= partBytes {
		if _, err = io.ReadFull(f, buf); err != nil {
			return nil, err
		}
		if err = s.uploadPart(ctx, bossFiles+"direct/upload", fields, meta.Name, "application/octet-stream", buf, &result); err != nil {
			return nil, err
		}
		if progress != nil {
			progress(meta.Bytes, meta.Bytes)
		}
	} else {
		if ticket.ID == "" {
			return nil, fmt.Errorf("%w: missing uploadID", ErrResponse)
		}
		fields["uploadID"] = ticket.ID
		var completed []Data
		for sent := int64(0); sent < meta.Bytes; {
			if err = ctx.Err(); err != nil {
				return nil, err
			}
			part := buf[:min(partBytes, meta.Bytes-sent)]
			if _, err = io.ReadFull(f, part); err != nil {
				return nil, err
			}
			fields["partNumber"] = number(int64(len(completed) + 1))
			var response struct {
				Part Data `json:"completedPartDTO"`
			}
			if err = s.uploadPart(ctx, bossFiles+"multipart/upload", fields, "blob", "application/octet-stream", part, &response); err != nil {
				return nil, fmt.Errorf("part %d: %w", len(completed)+1, err)
			}
			if len(response.Part) == 0 || response.Part[0] != '{' {
				return nil, fmt.Errorf("%w: missing completedPartDTO", ErrResponse)
			}
			completed = append(completed, response.Part)
			sent += int64(len(part))
			if progress != nil {
				progress(sent, meta.Bytes)
			}
		}
		finish := map[string]any{"bossKey": ticket.Key, "uploadID": ticket.ID, "folderName": number(merchantID), "bucketType": 3, "completedPartList": completed}
		if err = s.c.call(ctx, request{base: merchant, path: bossFiles + "multipart/complete", body: finish, write: true}, &result); err != nil {
			return nil, err
		}
	}
	if result.Key == "" {
		return nil, fmt.Errorf("%w: missing final attachment key", ErrResponse)
	}
	meta.FileID = result.Key
	return &meta, nil
}

// productImage validates JPG/PNG. For square-only categories the SDK fits
// the full original into a square canvas, without cropping text or changing the source file.
func productImage(filename string, square bool) ([]byte, string, error) {
	f, err := os.Open(filename)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, (20<<20)+1))
	if err != nil {
		return nil, "", err
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || len(b) > 20<<20 || (format != "jpeg" && format != "png") || cfg.Width <= 0 || cfg.Height <= 0 || max(cfg.Width, cfg.Height) > 6000 {
		return nil, "", invalid("product image format or size")
	}
	if !square || cfg.Width == cfg.Height {
		return b, format, nil
	}
	src, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, "", err
	}
	edge := max(cfg.Width, cfg.Height)
	dst := image.NewRGBA(image.Rect(0, 0, edge, edge))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(src.At(0, 0)), image.Point{}, draw.Src)
	draw.Draw(dst, src.Bounds().Add(image.Pt((edge-cfg.Width)/2, (edge-cfg.Height)/2)), src, image.Point{}, draw.Over)
	var buf bytes.Buffer
	if err = jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 95}); err != nil {
		return nil, "", err
	}
	if buf.Len() > 20<<20 {
		return nil, "", invalid("square image too large")
	}
	return buf.Bytes(), "jpeg", nil
}

// UploadProductImage uploads a public-facing listing image, not the purchased file.
func (s ShopService) UploadProductImage(ctx context.Context, file string, square bool) (string, error) {
	b, format, err := productImage(file, square)
	if err != nil {
		return "", err
	}
	var out struct {
		URL string `json:"url"`
	}
	if err = s.uploadPart(ctx, portalFiles+"image/upload", nil, "goods."+format, "image/"+format, b, &out); err != nil {
		return "", err
	}
	if out.URL == "" {
		return "", fmt.Errorf("%w: missing image URL", ErrResponse)
	}
	return out.URL, nil
}
