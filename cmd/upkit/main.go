// Command upkit runs a read-only smoke test. It never prints response bodies.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"time"

	up "github.com/guohuiyuan/bili-upkit"
)

type report struct {
	ctx             context.Context
	ok, empty, fail int
}

func (r *report) check(label string, value any, err error) {
	status := "OK"
	if err != nil {
		r.fail++
		var a *up.APIError
		var h *up.HTTPError
		switch {
		case errors.As(err, &a):
			status = fmt.Sprintf("API %d", a.Code)
		case errors.As(err, &h):
			status = fmt.Sprintf("HTTP %d", h.StatusCode)
		case errors.Is(err, up.ErrLogin):
			status = "LOGIN"
		case errors.Is(err, up.ErrResponse):
			status = "BAD RESPONSE"
		case errors.Is(err, up.ErrInvalid):
			status = "INVALID INPUT"
		default:
			status = "TRANSPORT ERROR"
		}
	} else {
		b, _ := json.Marshal(value)
		if string(b) == "null" || string(b) == "[]" || string(b) == "{}" {
			status = "EMPTY"
			r.empty++
		} else {
			r.ok++
		}
	}
	fmt.Printf("%-27s %s\n", label, status)
	select {
	case <-r.ctx.Done():
		os.Exit(130)
	case <-time.After(350 * time.Millisecond):
	}
}
func (r *report) test(label string) func(any, error) {
	return func(value any, err error) { r.check(label, value, err) }
}
func (r *report) list(label string) func(*up.ListPage, error) {
	return func(v *up.ListPage, err error) {
		if v == nil {
			r.check(label, nil, err)
		} else {
			r.check(label, v.Items, err)
		}
	}
}
func main() {
	filename := flag.String("env", ".env", "Cookie file (BILI_COOKIE takes precedence)")
	video := flag.String("video", "", "only check public video info, without cookies")
	virtual := flag.Int64("virtual", 0, "only inspect this merchant virtual item ID")
	live := flag.Bool("live", false, "only check live room settings without starting a broadcast")
	flag.Parse()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	r := report{ctx: ctx}
	if *video != "" {
		c, _ := up.New("")
		r.test("video.info")(c.Video().Info(ctx, *video))
	} else {
		c, err := up.NewFromEnv(*filename)
		if err != nil {
			fmt.Fprintln(os.Stderr, "Check BILI_COOKIE or -env file:", err)
			os.Exit(2)
		}
		if *virtual != 0 {
			item, err := c.Shop().VirtualItem(ctx, *virtual)
			if err != nil {
				r.check("shop.virtual", nil, err)
				os.Exit(1)
			}
			fmt.Printf("item=%d review=%d status=%d\n", item.ItemID, item.Review, item.Status)
			for _, sku := range item.SKUs {
				fmt.Printf("sku=%d yuan=%s stock=%d sales=%d files=%d\n", sku.ID, sku.PriceYuan, sku.Stock, sku.Sales, len(sku.Files))
				for i, f := range sku.Files {
					fmt.Printf("file=%d bytes=%s effective=%t downloadStatus=%d\n", i+1, f.Bytes, f.Effective, f.DownloadStatus)
				}
			}
			return
		}
		me, err := c.Me(ctx)
		r.check("account", me, err)
		if err != nil {
			os.Exit(1)
		}
		if *live {
			r.live(c, me.MID)
		} else {
			r.creator(c, me.MID)
			r.commerce(c)
		}
	}
	fmt.Printf("total=%d ok=%d empty=%d failed=%d\n", r.ok+r.empty+r.fail, r.ok, r.empty, r.fail)
	if r.fail > 0 {
		os.Exit(1)
	}
}

func (r *report) live(c *up.Client, uid int64) {
	ctx, s := r.ctx, c.Live()
	room, err := s.RoomByUID(ctx, uid)
	r.check("live.room", room, err)
	if err == nil {
		r.test("live.announcement")(s.Announcement(ctx, room.RoomID, uid))
	}
	r.test("live.preLive")(s.PreLive(ctx))
	r.test("live.areas")(s.Areas(ctx))
	r.test("live.coverHistory")(s.CoverHistory(ctx))
	r.test("live.tags")(s.Tags(ctx))
}

func (r *report) creator(c *up.Client, mid int64) {
	ctx, s, v, p := r.ctx, c.Creator(), c.Video(), up.Page{Size: 10}
	r.test("creator.stats")(s.Stats(ctx))
	r.test("creator.trend")(s.Trend(ctx, up.Views))
	r.test("creator.overview")(s.Overview(ctx, 0, 0))
	r.test("creator.graph")(s.Graph(ctx, 0, "play"))
	r.test("creator.traffic")(s.Traffic(ctx, 0))
	r.test("creator.fans")(s.Fans(ctx, 0))
	r.test("creator.fanGraph")(s.FanGraph(ctx, 0))
	r.test("creator.audience")(s.Audience(ctx, 0))
	r.test("creator.earnings")(s.Earnings(ctx, 1))
	r.test("creator.performance")(s.Performance(ctx, p))
	r.test("creator.danmaku")(s.Danmaku(ctx, p))
	r.test("creator.drafts")(s.Drafts(ctx, p))
	seasons, err := s.Seasons(ctx, p)
	r.check("creator.seasons", seasons, err)
	var groups struct {
		Seasons []struct {
			Sections struct{ Sections []struct{ ID int64 } }
		}
	}
	if json.Unmarshal(seasons, &groups) == nil && len(groups.Seasons) > 0 && len(groups.Seasons[0].Sections.Sections) > 0 {
		r.test("creator.section")(s.Section(ctx, groups.Seasons[0].Sections.Sections[0].ID))
	}
	r.test("creator.categories")(s.Categories(ctx))
	r.test("creator.templates")(s.Templates(ctx))
	r.test("creator.topics")(s.Topics(ctx, "科技"))
	r.test("creator.tags")(s.RecommendTags(ctx, 122))
	r.test("video.byUser")(v.ByUser(ctx, mid, p))
	r.test("video.search")(v.Search(ctx, "科技", 1))
	page, err := s.Archives(ctx, p)
	r.check("creator.archives", page, err)
	if page == nil {
		return
	}
	for _, item := range page.Items {
		a := item.Archive
		if a.State != 0 || a.BVID == "" {
			continue
		}
		detail, err := s.Archive(ctx, a.AID)
		r.check("creator.archive", detail, err)
		r.test("creator.analysis")(s.PlayAnalysis(ctx, a.BVID))
		r.test("creator.comments")(s.Comments(ctx, a.AID, p))
		r.test("video.info")(v.Info(ctx, a.BVID))
		r.test("video.stats")(v.Stats(ctx, a.BVID))
		r.test("video.pages")(v.Pages(ctx, a.BVID))
		r.test("video.tags")(v.Tags(ctx, a.BVID))
		r.test("video.related")(v.Related(ctx, a.BVID))
		r.test("video.comments")(v.Comments(ctx, a.AID, p))
		if detail != nil && len(detail.Videos) > 0 {
			cid := detail.Videos[0].CID
			r.test("creator.retention")(s.Retention(ctx, cid))
			r.test("video.player")(v.Player(ctx, a.BVID, cid))
			r.test("video.playURL")(v.PlayURL(ctx, a.BVID, cid, 80))
		}
		break
	}
}

func (r *report) commerce(c *up.Client) {
	ctx, w, s, p := r.ctx, c.Showcase(), c.Shop(), up.Page{Size: 10}
	r.test("showcase.account")(w.Account(ctx))
	r.test("showcase.settings")(w.Settings(ctx))
	r.test("showcase.candidates")(w.Candidates(ctx))
	r.test("showcase.promoted")(w.PromotedVideos(ctx, p))
	r.test("showcase.info")(w.Info(ctx))
	r.test("showcase.decoration")(w.Decoration(ctx))
	r.test("showcase.categories")(w.Categories(ctx))
	r.list("showcase.items")(w.Items(ctx, "", p))
	cart, err := w.Cart(ctx, "", p)
	if cart == nil {
		r.check("showcase.cart", nil, err)
	} else {
		r.check("showcase.cart", cart.Items, err)
	}
	goods, err := w.Search(ctx, up.GoodsQuery{Keyword: "鼠标", Page: p})
	if goods == nil {
		r.check("showcase.search", nil, err)
	} else {
		r.check("showcase.search", goods.Items, err)
	}
	r.test("shop.account")(s.Account(ctx))
	r.test("shop.info")(s.Info(ctx))
	r.test("shop.registration")(s.Registration(ctx))
	r.list("shop.products")(s.Products(ctx, p))
	orders, err := s.Orders(ctx, p)
	if orders == nil {
		r.check("shop.orders", nil, err)
	} else {
		r.check("shop.orders", orders.Orders, err)
	}
	r.list("shop.commissions")(s.Commissions(ctx, p))
	r.list("shop.afterSales")(s.AfterSales(ctx, p))
}
