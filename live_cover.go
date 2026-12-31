package upkit

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/url"
	"os"
	"strings"
)

type LiveCoverEntry struct {
	ID         int64  `json:"cover_id"`
	URL        string `json:"cover_url"`
	UploadedAt int64  `json:"upload_time"`
	UseStatus  int    `json:"use_status"`
	Score      int    `json:"score"`
}

func (s LiveService) CoverHistory(ctx context.Context) ([]LiveCoverEntry, error) {
	var out struct {
		Entries []LiveCoverEntry `json:"cover_history"`
	}
	err := s.c.call(ctx, request{base: liveAPI, path: preLive + "GetCoverHistory", query: url.Values{"platform": {"web"}, "build": {"1"}}}, &out)
	return out.Entries, err
}

// liveCoverImage fits the full image into Live Center's 4:3 canvas.
// Keeping the original aspect ratio avoids cutting off text.
func liveCoverImage(filename string) ([]byte, error) {
	f, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	const maxSize = 20 << 20
	b, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	if err != nil {
		return nil, err
	}
	cfg, kind, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || len(b) > maxSize || (kind != "jpeg" && kind != "png") || cfg.Width < 1 || cfg.Height < 1 || max(cfg.Width, cfg.Height) > 6000 {
		return nil, invalid("expected a JPEG or PNG up to 20 MiB and 6000 pixels per side")
	}
	src, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, invalid("damaged live cover")
	}
	const w, h = 720, 540
	if kind == "jpeg" && cfg.Width == w && cfg.Height == h {
		return b, nil
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	dw, dh := w, h
	if cfg.Width*h > cfg.Height*w {
		dh = max(1, w*cfg.Height/cfg.Width)
	} else {
		dw = max(1, h*cfg.Width/cfg.Height)
	}
	// Average the source pixels in each output cell for large images.
	for y := 0; y < dh; y++ {
		y0 := y * cfg.Height / dh
		y1 := max(y0+1, (y+1)*cfg.Height/dh)
		for x := 0; x < dw; x++ {
			x0 := x * cfg.Width / dw
			x1 := max(x0+1, (x+1)*cfg.Width/dw)
			var red, green, blue uint64
			for j := y0; j < y1; j++ {
				for i := x0; i < x1; i++ {
					r, g, b, a := src.At(i, j).RGBA()
					red += uint64(r + 65535 - a)
					green += uint64(g + 65535 - a)
					blue += uint64(b + 65535 - a)
				}
			}
			scale := uint64((y1-y0)*(x1-x0)) * 257
			dst.SetRGBA(x+(w-dw)/2, y+(h-dh)/2, color.RGBA{uint8(red / scale), uint8(green / scale), uint8(blue / scale), 255})
		}
	}
	var buf bytes.Buffer
	if err = jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 90}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func liveCoverURL(link string) (string, error) {
	if strings.HasPrefix(link, "//") {
		link = "https:" + link
	}
	u, err := url.Parse(link)
	if err != nil || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Port() != "" || !strings.HasSuffix(u.Hostname(), ".hdslb.com") || !strings.HasPrefix(u.Path, "/bfs/live/") || len(u.Path) <= len("/bfs/live/") || u.Fragment != "" {
		return "", invalid("expected a Bilibili live cover URL")
	}
	u.Scheme = "https"
	return u.String(), nil
}

// ValidateLiveCover checks whether a local file can be prepared for upload.
func ValidateLiveCover(filename string) error {
	_, err := liveCoverImage(filename)
	return err
}

// UploadCover uploads a local image without changing the account's main cover.
func (s LiveService) UploadCover(ctx context.Context, filename string) (string, error) {
	if s.c.account.sess == "" {
		return "", ErrLogin
	}
	if s.c.account.csrf == "" {
		return "", ErrCSRF
	}
	b, err := liveCoverImage(filename)
	if err != nil {
		return "", err
	}
	var response struct {
		Location string `json:"location"`
	}
	r := request{base: api, path: "/x/upload/web/image", query: url.Values{"csrf": {s.c.account.csrf}}}
	if err = s.c.uploadPart(ctx, r, map[string]string{"bucket": "live", "dir": "new_room_cover"}, "cover.jpg", "image/jpeg", b, &response); err != nil {
		return "", err
	}
	link, err := liveCoverURL(response.Location)
	if err != nil {
		return "", fmt.Errorf("%w: live cover location", ErrResponse)
	}
	return link, nil
}

// SetCover submits the main landscape cover for the signed-in account.
// Use a URL returned by UploadCover or CoverHistory.
func (s LiveService) SetCover(ctx context.Context, link string) error {
	link, err := liveCoverURL(link)
	if err != nil {
		return err
	}
	return s.post(ctx, preLive+"UpdatePreLiveInfo", url.Values{"platform": {"web"}, "mobi_app": {"web"}, "build": {"1"}, "cover": {link}, "coverVertical": {""}, "liveDirectionType": {"1"}}, nil)
}

// SetCoverFile uploads and submits a new main cover. A nonempty URL on
// failure means the upload succeeded and can be reused after reconciliation.
func (s LiveService) SetCoverFile(ctx context.Context, filename string) (string, error) {
	link, err := s.UploadCover(ctx, filename)
	if err != nil {
		return "", err
	}
	return link, s.SetCover(ctx, link)
}
