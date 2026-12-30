package upkit

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// UploadCover uploads an image without modifying any submission.
func (s CreatorService) UploadCover(ctx context.Context, image []byte) (string, error) {
	mime := http.DetectContentType(image)
	if mime != "image/jpeg" && mime != "image/png" && mime != "image/webp" {
		return "", invalid("cover format")
	}
	form := url.Values{"csrf": {s.c.account.csrf}, "cover": {"data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(image)}}
	var result struct {
		URL string `json:"url"`
	}
	err := s.c.call(ctx, request{base: member, path: "/x/vu/web/cover/up", body: form, write: true, query: url.Values{"ts": {number(time.Now().UnixMilli())}}}, &result)
	if err == nil && result.URL == "" {
		err = ErrResponse
	}
	return result.URL, err
}

type SubmissionPart struct {
	Filename string `json:"filename"`
	CID      int64  `json:"cid"`
	Title    string `json:"title"`
	Desc     string `json:"desc"`
}
type Submission struct {
	Title       string
	Category    int
	Copyright   int // 1 original, 2 reprint
	Source      string
	Cover       string
	Tags        []string
	Description string
	Videos      []SubmissionPart
	// Extra carries additional web fields, e.g. dtime, dynamic, subtitle.
	Extra map[string]any
}
type Receipt struct {
	AID  int64  `json:"aid"`
	BVID string `json:"bvid"`
}

func (s CreatorService) publish(ctx context.Context, aid int64, in Submission) (*Receipt, error) {
	if len(in.Videos) == 0 || strings.TrimSpace(in.Title) == "" || in.Category <= 0 || len(in.Tags) == 0 {
		return nil, invalid("title, category, tags and videos required")
	}
	if in.Copyright != 1 && in.Copyright != 2 || in.Copyright == 2 && in.Source == "" {
		return nil, invalid("copyright/source")
	}
	for _, tag := range in.Tags {
		if strings.TrimSpace(tag) == "" {
			return nil, invalid("empty tag")
		}
	}
	for _, part := range in.Videos {
		if part.CID <= 0 || part.Title == "" || strings.TrimSpace(part.Filename) == "" ||
			strings.ContainsAny(part.Filename, "/\\") || strings.HasSuffix(strings.ToLower(part.Filename), ".mp4") {
			return nil, invalid("video part, use the UPOS filename without extension")
		}
	}
	csrf := s.c.account.csrf
	b := map[string]any{
		"title": in.Title, "tid": in.Category, "tag": strings.Join(in.Tags, ","),
		"cover": in.Cover, "videos": in.Videos, "desc": in.Description,
		"copyright": in.Copyright, "source": in.Source, "csrf": csrf,
	}
	for key, value := range in.Extra {
		if _, exists := b[key]; exists || key == "aid" {
			return nil, invalid("reserved submission field")
		}
		b[key] = value
	}
	path := "/x/vu/web/add/v3"
	if aid > 0 {
		path = "/x/vu/web/edit"
		b["aid"] = aid
	} else {
		for key, value := range map[string]any{"desc_format_id": 9999, "recreate": -1, "no_reprint": 1, "web_os": 3, "subtitle": map[string]any{"open": 0, "lan": ""}} {
			if _, ok := b[key]; !ok {
				b[key] = value
			}
		}
	}
	var receipt Receipt
	err := s.c.call(ctx, request{base: member, path: path, write: true, query: url.Values{"csrf": {csrf}, "ts": {number(time.Now().UnixMilli())}}, body: b}, &receipt)
	if err != nil {
		return nil, err
	}
	if aid > 0 {
		receipt.AID = aid
	}
	if receipt.AID <= 0 {
		return nil, ErrResponse
	}
	return &receipt, nil
}

// Submit sends an actual submission for review. It never retries automatically.
func (s CreatorService) Submit(ctx context.Context, in Submission) (*Receipt, error) {
	return s.publish(ctx, 0, in)
}

// Edit replaces the specified submission. Supply the complete metadata and all parts.
func (s CreatorService) Edit(ctx context.Context, aid int64, in Submission) (*Receipt, error) {
	if aid <= 0 {
		return nil, invalid("aid")
	}
	return s.publish(ctx, aid, in)
}

func (s CreatorService) CreateSeason(ctx context.Context, title, desc, cover string) (Data, error) {
	if strings.TrimSpace(title) == "" || cover == "" {
		return nil, invalid("season title/cover")
	}
	form := url.Values{"title": {title}, "desc": {desc}, "cover": {cover}, "csrf": {s.c.account.csrf}}
	return read[Data](ctx, s.c, request{base: member, path: "/x2/creative/web/season/add", write: true, body: form})
}

type Episode struct {
	AID         int64  `json:"aid"`
	CID         int64  `json:"cid"`
	Title       string `json:"title"`
	ChargingPay int    `json:"charging_pay"`
}

func (s CreatorService) AddEpisodes(ctx context.Context, sectionID int64, episodes ...Episode) error {
	if sectionID <= 0 || len(episodes) == 0 {
		return ErrInvalid
	}
	for _, episode := range episodes {
		if episode.AID <= 0 || episode.CID <= 0 || episode.Title == "" {
			return invalid("episode")
		}
	}
	return s.c.call(ctx, request{
		base: member, path: "/x2/creative/web/season/section/episodes/add", write: true,
		query: url.Values{"csrf": {s.c.account.csrf}},
		body:  map[string]any{"sectionId": sectionID, "episodes": episodes},
	}, nil)
}
