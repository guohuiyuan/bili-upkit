package upkit

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestCreatorWrites(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" && r.URL.Path != navPath {
			t.Error("expected POST")
		}
		switch r.URL.Path {
		case navPath:
			fmt.Fprint(w, `{"code":0,"data":{"wbi_img":{"img_url":"https://i0.hdslb.com/7cd084941338484aae1ad9425b84077c.png","sub_url":"https://i0.hdslb.com/4932caff0ff746eab6f01bf08b70ac45.png"}}}`)
			return
		case "/x2/creative/web/season/add":
			if r.FormValue("title") != "demo" || r.FormValue("csrf") != "test-csrf" {
				t.Error("season form")
			}
		case "/x2/creative/web/season/section/episodes/add":
			b := decodeBody(t, r)
			if r.URL.Query().Get("csrf") != "test-csrf" || b["sectionId"] != float64(42) {
				t.Error("episode submission")
			}
		case "/x/v2/reply/add":
			if r.FormValue("csrf") != "test-csrf" || r.FormValue("message") != "hello" || r.URL.Query().Get("w_rid") == "" {
				t.Error("reply request")
			}
		case windowBase + "/items/delete":
			if fmt.Sprint(decodeBody(t, r)["oneIdList"]) != "[51]" {
				t.Error("wrong showcase IDs")
			}
		case cbp + "/web/selectionCart/item/delete":
			if fmt.Sprint(decodeBody(t, r)["itemIds"]) != "[21]" {
				t.Error("wrong cart IDs")
			}
			fmt.Fprint(w, `{"code":0,"data":{"infos":[{"resCode":0}]}}`)
			return
		default:
			t.Error("unexpected request", r.URL.Path)
		}
		fmt.Fprint(w, `{"code":0,"data":{"id":42}}`)
	})
	if strings.Contains(fmt.Sprintf("%v %+v %#v", c, c, c), "test-") {
		t.Fatal("client formatting leaked credentials")
	}
	ctx := context.Background()
	if _, err := c.Creator().CreateSeason(ctx, "demo", "intro", "cover"); err != nil {
		t.Fatal(err)
	}
	if err := c.Creator().AddEpisodes(ctx, 42, Episode{AID: 2, CID: 3, Title: "part"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Video().Reply(ctx, 2, 0, 0, "hello"); err != nil {
		t.Fatal(err)
	}
	if err := c.Showcase().Remove(ctx, 51); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Showcase().RemoveFromCart(ctx, "21"); err != nil {
		t.Fatal(err)
	}
}

func TestShopQueryParameters(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "shop.bilibili.com" || r.Header.Get("Origin") != merchant {
			t.Error("wrong merchant origin")
		}
		if r.Method == "POST" {
			body := decodeBody(t, r)
			field := "pageNum"
			if r.URL.Path == "/mall-merchant-scm/settle/merchant/commSettle/page" {
				field = "page"
			}
			if body[field] != float64(3) || body["pageSize"] != float64(5) {
				t.Error(body)
			}
		} else if r.URL.Query().Get("orderId") != "12345678901234567890" {
			t.Error("invalid order ID")
		}
		fmt.Fprint(w, `{"code":0,"data":{"total":0,"list":[]}}`)
	})
	ctx, s, p := context.Background(), c.Shop(), Page{Number: 3, Size: 5}
	if _, err := s.Products(ctx, p, 1, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Commissions(ctx, p); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AfterSales(ctx, p); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Order(ctx, "12345678901234567890"); err != nil {
		t.Fatal(err)
	}
}
