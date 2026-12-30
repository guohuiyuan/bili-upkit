package upkit

import (
	"context"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

type Stats struct {
	Views     int64 `json:"view"`
	Likes     int64 `json:"like"`
	Coins     int64 `json:"coin"`
	Favorites int64 `json:"favorite"`
	Shares    int64 `json:"share"`
	Replies   int64 `json:"reply"`
	Danmaku   int64 `json:"danmaku"`
}

type Part struct {
	CID      int64  `json:"cid"`
	Page     int    `json:"page"`
	Title    string `json:"part"`
	Duration int    `json:"duration"`
}
type Video struct {
	AID         int64  `json:"aid"`
	BVID        string `json:"bvid"`
	CID         int64  `json:"cid"`
	Title       string `json:"title"`
	Description string `json:"desc"`
	Cover       string `json:"pic"`
	Published   int64  `json:"pubdate"`
	Duration    int    `json:"duration"`
	Owner       struct {
		MID  int64  `json:"mid"`
		Name string `json:"name"`
	} `json:"owner"`
	Stats Stats  `json:"stat"`
	Parts []Part `json:"pages"`
}

var bvPattern = regexp.MustCompile(`^BV[0-9A-Za-z]{10}$`)

// ParseVideoID accepts a BV number, av number, decimal aid or a full video link.
// It parses locally without following user-provided URLs.
func ParseVideoID(input string) (url.Values, error) {
	id := strings.TrimSpace(input)
	if strings.Contains(id, "://") {
		u, err := url.Parse(id)
		if err != nil || (u.Hostname() != "www.bilibili.com" && u.Hostname() != "m.bilibili.com" && u.Hostname() != "bilibili.com") || !strings.HasPrefix(u.Path, "/video/") {
			return nil, invalid("video link")
		}
		id = strings.TrimSuffix(strings.TrimPrefix(u.Path, "/video/"), "/")
	}
	if bvPattern.MatchString(id) {
		return url.Values{"bvid": {id}}, nil
	}
	id = strings.TrimPrefix(strings.TrimPrefix(id, "av"), "AV")
	aid, err := strconv.ParseInt(id, 10, 64)
	if err != nil || aid <= 0 {
		return nil, invalid("video ID")
	}
	return url.Values{"aid": {number(aid)}}, nil
}

func videoRead[T any](ctx context.Context, s VideoService, path, id string) (T, error) {
	q, err := ParseVideoID(id)
	if err != nil {
		var zero T
		return zero, err
	}
	return read[T](ctx, s.c, request{base: api, path: path, query: q, public: true})
}

func (s VideoService) Info(ctx context.Context, id string) (*Video, error) {
	return videoRead[*Video](ctx, s, "/x/web-interface/view", id)
}
func (s VideoService) Stats(ctx context.Context, id string) (*Stats, error) {
	v, err := s.Info(ctx, id)
	if err != nil {
		return nil, err
	}
	if v == nil {
		return nil, ErrResponse
	}
	return &v.Stats, nil
}
func (s VideoService) Pages(ctx context.Context, id string) ([]Part, error) {
	return videoRead[[]Part](ctx, s, "/x/player/pagelist", id)
}
func (s VideoService) Tags(ctx context.Context, id string) (Data, error) {
	return videoRead[Data](ctx, s, "/x/web-interface/view/detail/tag", id)
}
func (s VideoService) Related(ctx context.Context, id string) (Data, error) {
	return videoRead[Data](ctx, s, "/x/web-interface/archive/related", id)
}
func (s VideoService) player(ctx context.Context, path, id string, cid int64, quality int) (Data, error) {
	q, err := ParseVideoID(id)
	if err != nil {
		return nil, err
	}
	if cid < 0 || quality < 0 {
		return nil, ErrInvalid
	}
	if cid == 0 {
		v, err := s.Info(ctx, id)
		if err != nil {
			return nil, err
		}
		if v == nil || v.CID <= 0 {
			return nil, ErrResponse
		}
		cid = v.CID
	}
	q.Set("cid", number(cid))
	if quality > 0 {
		if q.Has("aid") {
			q.Set("avid", q.Get("aid"))
			q.Del("aid")
		}
		q.Set("qn", strconv.Itoa(quality))
		q.Set("fnval", "4048")
		q.Set("fourk", "1")
	}
	return read[Data](ctx, s.c, request{base: api, path: path, query: q, public: true, signed: true})
}

// PlayURL requests DASH streams. A zero CID selects the first part.
func (s VideoService) PlayURL(ctx context.Context, id string, cid int64, quality int) (Data, error) {
	if quality == 0 {
		quality = 80
	}
	return s.player(ctx, "/x/player/wbi/playurl", id, cid, quality)
}

// Player returns player metadata including subtitle tracks and chapter markers.
func (s VideoService) Player(ctx context.Context, id string, cid int64) (Data, error) {
	return s.player(ctx, "/x/player/wbi/v2", id, cid, 0)
}

func (s VideoService) Comments(ctx context.Context, aid int64, p Page) (Data, error) {
	if aid < 1 {
		return nil, invalid("aid")
	}
	q, err := p.query()
	if err != nil {
		return nil, err
	}
	q.Set("type", "1")
	q.Set("oid", number(aid))
	return read[Data](ctx, s.c, request{base: api, path: "/x/v2/reply", query: q, public: true})
}

func (s VideoService) ByUser(ctx context.Context, mid int64, p Page) (Data, error) {
	if mid < 1 {
		return nil, invalid("mid")
	}
	q, err := p.query()
	if err != nil {
		return nil, err
	}
	q.Set("mid", number(mid))
	q.Set("order", "pubdate")
	return read[Data](ctx, s.c, request{base: api, path: "/x/space/wbi/arc/search", query: q, public: true, signed: true})
}
func (s VideoService) Search(ctx context.Context, keyword string, page int) (Data, error) {
	if strings.TrimSpace(keyword) == "" || page < 1 {
		return nil, ErrInvalid
	}
	q := url.Values{"search_type": {"video"}, "keyword": {keyword}, "page": {strconv.Itoa(page)}}
	return read[Data](ctx, s.c, request{base: api, path: "/x/web-interface/wbi/search/type", query: q, public: true, signed: true})
}

// Reply posts a top-level comment when root and parent are zero.
func (s VideoService) Reply(ctx context.Context, aid, root, parent int64, message string) (Data, error) {
	if aid <= 0 || root < 0 || parent < 0 || (root == 0) != (parent == 0) || strings.TrimSpace(message) == "" {
		return nil, ErrInvalid
	}
	form := url.Values{"oid": {number(aid)}, "type": {"1"}, "root": {number(root)}, "parent": {number(parent)}, "message": {message}, "csrf": {s.c.account.csrf}, "plat": {"1"}}
	return read[Data](ctx, s.c, request{base: api, path: "/x/v2/reply/add", query: url.Values{}, body: form, write: true, signed: true})
}
