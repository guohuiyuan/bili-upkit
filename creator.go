package upkit

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
)

type CreatorStats struct {
	Views        int64 `json:"total_click"`
	Fans         int64 `json:"total_fans"`
	Likes        int64 `json:"total_like"`
	Favorites    int64 `json:"total_fav"`
	Coins        int64 `json:"total_coin"`
	Replies      int64 `json:"total_reply"`
	Danmaku      int64 `json:"total_dm"`
	Shares       int64 `json:"total_share"`
	Charges      int64 `json:"total_elec"`
	NewViews     int64 `json:"incr_click"`
	NewFans      int64 `json:"incr_fans"`
	NewLikes     int64 `json:"inc_like"`
	NewFavorites int64 `json:"inc_fav"`
	NewCoins     int64 `json:"inc_coin"`
	NewReplies   int64 `json:"incr_reply"`
	NewDanmaku   int64 `json:"incr_dm"`
	NewShares    int64 `json:"inc_share"`
	NewCharges   int64 `json:"inc_elec"`
}
type Metric int

const (
	Views Metric = iota + 1
	Danmaku
	Replies
	Shares
	Coins
	Favorites
	Charges
	Likes
)

type TrendPoint struct {
	Date  int64 `json:"date_key"`
	Delta int64 `json:"total_inc"`
}
type Archive struct {
	AID              int64  `json:"aid"`
	BVID             string `json:"bvid"`
	Title            string `json:"title"`
	Description      string `json:"desc"`
	Cover            string `json:"cover"`
	Category         int    `json:"tid"`
	Tags             string `json:"tag"`
	State            int    `json:"state"`
	StateDescription string `json:"state_desc"`
	Duration         int    `json:"duration"`
	Published        int64  `json:"ptime"`
}
type Audit struct {
	Archive  Archive `json:"Archive"`
	Category string  `json:"typename"`
	Stats    Stats   `json:"stat"`
}
type ArchivePage struct {
	Page struct {
		Number int `json:"pn"`
		Size   int `json:"ps"`
		Count  int `json:"count"`
	} `json:"page"`
	Items []Audit `json:"arc_audits"`
}
type ArchiveDetail struct {
	Archive Archive `json:"archive"`
	Videos  []struct {
		CID      int64  `json:"cid"`
		Index    int    `json:"index"`
		Title    string `json:"title"`
		Duration int    `json:"duration"`
	} `json:"videos"`
}

func (s CreatorService) get(ctx context.Context, path string, q url.Values) (Data, error) {
	return read[Data](ctx, s.c, request{base: member, path: path, query: q})
}

// Stats may return nil, nil when a new account has no statistics yet.
func (s CreatorService) Stats(ctx context.Context) (*CreatorStats, error) {
	return read[*CreatorStats](ctx, s.c, request{base: member, path: "/x/web/index/stat"})
}
func (s CreatorService) Trend(ctx context.Context, m Metric) ([]TrendPoint, error) {
	if m < Views || m > Likes {
		return nil, invalid("metric")
	}
	return read[[]TrendPoint](ctx, s.c, request{base: member, path: "/x/web/data/pandect", query: url.Values{"type": {strconv.Itoa(int(m))}}})
}
func (s CreatorService) Overview(ctx context.Context, period, tab int) (Data, error) {
	return s.get(ctx, "/x/web/data/v2/overview/stat/num", url.Values{"period": {strconv.Itoa(period)}, "tab": {strconv.Itoa(tab)}})
}
func (s CreatorService) Graph(ctx context.Context, period int, metric string) (Data, error) {
	if metric == "" {
		return nil, invalid("metric")
	}
	return s.get(ctx, "/x/web/data/v2/overview/stat/graph", url.Values{"period": {strconv.Itoa(period)}, "type": {metric}})
}
func (s CreatorService) Traffic(ctx context.Context, period int) (Data, error) {
	return s.get(ctx, "/x/web/data/v2/overview/source", url.Values{"period": {strconv.Itoa(period)}})
}
func (s CreatorService) Fans(ctx context.Context, period int) (Data, error) {
	return s.get(ctx, "/x/web/data/v2/fans/stat/num", url.Values{"period": {strconv.Itoa(period)}})
}
func (s CreatorService) FanGraph(ctx context.Context, period int) (Data, error) {
	return s.get(ctx, "/x/web/data/v2/fans/stat/graph", url.Values{"period": {strconv.Itoa(period)}, "type": {"all_fans"}})
}
func (s CreatorService) Audience(ctx context.Context, period int) (Data, error) {
	return s.get(ctx, "/x/web/data/v2/fans/stat/portrayal", url.Values{"period": {strconv.Itoa(period)}})
}
func (s CreatorService) Earnings(ctx context.Context, period int) (Data, error) {
	return read[Data](ctx, s.c, request{base: api, path: "/x/earnings/up/index/income", query: url.Values{"period": {strconv.Itoa(period)}}})
}
func (s CreatorService) Archives(ctx context.Context, p Page) (*ArchivePage, error) {
	q, err := p.query()
	if err != nil {
		return nil, err
	}
	return read[*ArchivePage](ctx, s.c, request{base: member, path: "/x2/creative/web/archives/sp", query: q})
}

// WalkArchives streams distinct submissions from page 1. A callback error stops pagination.
func (s CreatorService) WalkArchives(ctx context.Context, visit func(Audit) error) error {
	if visit == nil {
		return invalid("visit")
	}
	seen := make(map[int64]bool)
	for n := 1; ; n++ {
		page, err := s.Archives(ctx, Page{Number: n})
		if err != nil {
			return err
		}
		if page == nil {
			return ErrResponse
		}
		before := len(seen)
		for _, a := range page.Items {
			if err := ctx.Err(); err != nil {
				return err
			}
			if a.Archive.AID <= 0 {
				return ErrResponse
			}
			if seen[a.Archive.AID] {
				continue
			}
			if err := visit(a); err != nil {
				return err
			}
			seen[a.Archive.AID] = true
		}
		if len(seen) >= page.Page.Count {
			return nil
		}
		if len(seen) == before {
			return fmt.Errorf("%w: archives page %d made no progress", ErrResponse, n)
		}
	}
}
func (s CreatorService) Archive(ctx context.Context, aid int64) (*ArchiveDetail, error) {
	if aid <= 0 {
		return nil, invalid("aid")
	}
	return read[*ArchiveDetail](ctx, s.c, request{base: member, path: "/x/web/archive/videos", query: url.Values{"aid": {number(aid)}}})
}
func (s CreatorService) Performance(ctx context.Context, p Page) (Data, error) {
	if p.Size > 20 {
		return nil, invalid("performance page size > 20")
	}
	q, err := p.query()
	if err != nil {
		return nil, err
	}
	q.Set("scene", "archive_compare")
	q.Set("order", "0")
	return s.get(ctx, "/x/web/data/archive/index", q)
}
func (s CreatorService) Retention(ctx context.Context, cid int64) (Data, error) {
	if cid <= 0 {
		return nil, invalid("cid")
	}
	return s.get(ctx, "/x/web/data/v2/archive/analyze/graph", url.Values{"cid": {number(cid)}})
}
func (s CreatorService) PlayAnalysis(ctx context.Context, bvid string) (Data, error) {
	if !bvPattern.MatchString(bvid) {
		return nil, invalid("bvid")
	}
	return s.get(ctx, "/x/web/data/archive_diagnose/play_analyze", url.Values{"bvid": {bvid}})
}
func (s CreatorService) Comments(ctx context.Context, aid int64, p Page) (Data, error) {
	if aid <= 0 {
		return nil, invalid("aid")
	}
	q, err := p.query()
	if err != nil {
		return nil, err
	}
	q.Set("type", "1")
	q.Set("oid", number(aid))
	q.Set("order", "0")
	return read[Data](ctx, s.c, request{base: api, path: "/x/v2/reply/up/fulllist", query: q})
}
func (s CreatorService) Danmaku(ctx context.Context, p Page) (Data, error) {
	q, err := p.query()
	if err != nil {
		return nil, err
	}
	return s.get(ctx, "/x/web/danmu/recent", q)
}
func (s CreatorService) Drafts(ctx context.Context, p Page) (Data, error) {
	q, err := p.query()
	if err != nil {
		return nil, err
	}
	return s.get(ctx, "/x/vupre/web/draft/list", q)
}
func (s CreatorService) Seasons(ctx context.Context, p Page) (Data, error) {
	q, err := p.query()
	if err != nil {
		return nil, err
	}
	return s.get(ctx, "/x2/creative/web/seasons", q)
}
func (s CreatorService) Section(ctx context.Context, id int64) (Data, error) {
	if id <= 0 {
		return nil, invalid("section ID")
	}
	return s.get(ctx, "/x2/creative/web/season/section", url.Values{"id": {number(id)}})
}
func (s CreatorService) Categories(ctx context.Context) (Data, error) {
	return s.get(ctx, "/x/vupre/web/archive/human/type2/list", nil)
}
func (s CreatorService) Templates(ctx context.Context) (Data, error) {
	return s.get(ctx, "/x/vupre/web/tpls", nil)
}
func (s CreatorService) Topics(ctx context.Context, keyword string) (Data, error) {
	return s.get(ctx, "/x/vupre/web/topic/search", url.Values{"keywords": {keyword}, "page_size": {"20"}})
}
func (s CreatorService) RecommendTags(ctx context.Context, tid int) (Data, error) {
	if tid <= 0 {
		return nil, invalid("tid")
	}
	return s.get(ctx, "/x/vupre/web/tag/recommend", url.Values{"typeid": {strconv.Itoa(tid)}})
}
