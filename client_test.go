package upkit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Redirect SDK traffic to a real local HTTP listener, retaining the target Host.
func testServer(t *testing.T, h http.HandlerFunc) Option {
	t.Helper()
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	host := strings.TrimPrefix(server.URL, "http://")
	return WithTransport(transportFunc(func(r *http.Request) (*http.Response, error) {
		clone := r.Clone(r.Context())
		clone.Host = r.URL.Host
		clone.URL.Scheme = "http"
		clone.URL.Host = host
		return server.Client().Transport.RoundTrip(clone)
	}))
}
func testClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	c, err := New("SESSDATA=test-session; bili_jct=test-csrf; buvid3=device", testServer(t, h))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestEnvAndSeparation(t *testing.T) {
	t.Setenv("BILI_COOKIE", "")
	t.Setenv("BILI_SHOP_COOKIE", "")
	filename := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(filename, []byte("BILI_COOKIE=\"SESSDATA=test%2Cx; bili_jct=jct; extra=abc=123\"\r\nBILI_SHOP_COOKIE='SESSDATA=shop; extra=store'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := NewFromEnv(filename, testServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host == "shop.bilibili.com" {
			if r.Header.Get("Cookie") != "SESSDATA=shop; extra=store" {
				t.Error("wrong shop cookie")
			}
			fmt.Fprint(w, `{"code":0,"data":{"uid":123}}`)
		} else {
			if r.Header.Get("Cookie") != "SESSDATA=test%2Cx; bili_jct=jct; extra=abc=123" {
				t.Error("wrong account cookie")
			}
			fmt.Fprint(w, `{"code":0,"data":{"mid":123,"isLogin":true}}`)
		}
	}))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err = c.Me(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Shop().Account(ctx); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BILI_COOKIE", "SESSDATA=override")
	c, err = NewFromEnv(filename)
	if err != nil || c.account.sess != "override" || c.shop.sess != "override" {
		t.Fatal("env must take priority as a unit")
	}
}
func TestAuthAndErrors(t *testing.T) {
	ctx := context.Background()
	guest, _ := New("")
	if _, err := guest.Creator().Stats(ctx); !errors.Is(err, ErrLogin) {
		t.Fatal(err)
	}
	noCSRF, _ := New("SESSDATA=abc")
	if err := noCSRF.Showcase().Remove(ctx, 12); !errors.Is(err, ErrCSRF) {
		t.Fatal(err)
	}
	if _, err := New("SESSDATA=test\r\nX: bad"); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		raw  string
		want error
	}{
		{`{"code":-101,"message":"test-session"}`, ErrLogin},
		{`{"code":-111,"msg":"test-csrf"}`, ErrCSRF},
		{`{"success":false,"code":81211100}`, ErrLogin},
		{`{}`, ErrResponse}, {`<html>`, ErrResponse}, {`{"code":0}`, ErrResponse},
	} {
		c := testClient(t, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, tc.raw) })
		_, err := c.Creator().Stats(ctx)
		if !errors.Is(err, tc.want) || strings.Contains(err.Error(), "test-") {
			t.Fatalf("unexpected error %v", err)
		}
	}
	var calls atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Redirect(w, r, "https://shop.bilibili.com/other", 302)
	})
	_, err := c.Creator().Stats(ctx)
	var he *HTTPError
	if !errors.As(err, &he) || he.StatusCode != 302 || calls.Load() != 1 {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = c.Me(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestVideoIDs(t *testing.T) {
	for id, want := range map[string]string{"https://www.bilibili.com/video/BV1xx411c7mD/?p=2": "bvid=BV1xx411c7mD", "av2": "aid=2", "12345": "aid=12345"} {
		q, err := ParseVideoID(id)
		if err != nil || q.Encode() != want {
			t.Fatal(id, q, err)
		}
	}
	for _, bad := range []string{"0", "BV12", "av-1", "https://example.org/video/av2"} {
		if _, err := ParseVideoID(bad); !errors.Is(err, ErrInvalid) {
			t.Fatal(bad)
		}
	}
}

func TestWBI(t *testing.T) {
	// Fixed protocol fixture independent of current site keys and wall clock.
	q := url.Values{"foo": {"114"}, "bar": {"514"}, "zab": {"1919810"}}
	signQuery(q, "ea1db124af3c7062474693fa704f4ff8", 1702204169)
	if q.Get("w_rid") != "8f6f2b5b3d485fe1886cec6a0be8c5d4" {
		t.Fatal(q)
	}
}
func TestConcurrentGuestPlayer(t *testing.T) {
	var count atomic.Int32
	c, err := New("", testServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/x/web-interface/nav":
			count.Add(1)
			fmt.Fprint(w, `{"code":-101,"data":{"wbi_img":{"img_url":"https://i0.hdslb.com/7cd084941338484aae1ad9425b84077c.png","sub_url":"https://i0.hdslb.com/4932caff0ff746eab6f01bf08b70ac45.png"}}}`)
		case "/x/web-interface/view":
			fmt.Fprint(w, `{"code":0,"data":{"cid":32,"stat":{"view":51}}}`)
		case "/x/player/wbi/playurl":
			q := r.URL.Query()
			if q.Get("avid") != "2" || q.Get("cid") != "32" || len(q.Get("w_rid")) != 32 || q.Get("wts") == "" {
				t.Error("bad signed request")
			}
			fmt.Fprint(w, `{"code":0,"data":{"quality":80}}`)
		default:
			t.Error(r.URL.Path)
		}
	}))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.Video().PlayURL(ctx, "av2", 0, 0); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if count.Load() != 1 {
		t.Fatal("WBI key was not cached")
	}
	stats, err := c.Video().Stats(ctx, "av2")
	if err != nil || stats.Views != 51 {
		t.Fatal(stats, err)
	}
}
func TestWalkArchives(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/x2/creative/web/archives/sp" || r.Header.Get("Origin") != member {
			t.Error("wrong request")
		}
		switch r.URL.Query().Get("pn") {
		case "1":
			fmt.Fprint(w, `{"code":0,"data":{"page":{"count":3},"arc_audits":[{"Archive":{"aid":2}},{"Archive":{"aid":1}}]}}`)
		case "2":
			fmt.Fprint(w, `{"code":0,"data":{"page":{"count":3},"arc_audits":[{"Archive":{"aid":1}},{"Archive":{"aid":3}}]}}`)
		default:
			t.Error("extra page")
		}
	})
	var ids []int64
	err := c.Creator().WalkArchives(context.Background(), func(a Audit) error { ids = append(ids, a.Archive.AID); return nil })
	if err != nil || fmt.Sprint(ids) != "[2 1 3]" {
		t.Fatal(ids, err)
	}
}

func decodeBody(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		t.Error(err)
	}
	var b map[string]any
	if err = json.Unmarshal(raw, &b); err != nil {
		t.Error(err)
	}
	return b
}
func TestCommerce(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, windowBase) && (r.Header.Get("scene") != "decorate" || r.Header.Get("sourceKey") != "mall-up") {
			t.Error("missing decoration headers")
		}
		switch r.URL.Path {
		case windowBase + "/items/query":
			b := decodeBody(t, r)
			if b["pageNo"] != float64(2) || b["itemsName"] != "demo" {
				t.Error(b)
			}
			fmt.Fprint(w, `{"status":"success","result":{"list":[{"oneId":9007199254740993}],"total":1}}`)
		case windowBase + "/items/top":
			if decodeBody(t, r)["opType"] != float64(2) {
				t.Error("opType")
			}
			fmt.Fprint(w, `{"code":0}`)
		case cbp + "/web/cmc/goods/list":
			if r.URL.Query().Get("goodsName") != "test & 搜索" {
				t.Error("query encoding")
			}
			fmt.Fprint(w, `{"code":0,"data":{"data":[{"itemId":"21","outerId":"13","sourceType":1}]}}`)
		case cbp + "/web/selectionCart/item/add":
			if decodeBody(t, r)["fromType"] != float64(24) {
				t.Error("fromType")
			}
			fmt.Fprint(w, `{"code":0,"data":{"infos":[{"resCode":1008,"resMsg":"cannot add"}]}}`)
		case cbp + "/web/cmc/goods/item/batch/add":
			fmt.Fprint(w, `{"success":true,"data":"task-123"}`)
		case cbp + "/web/cmc/goods/item/batch/add/result/task-123":
			fmt.Fprint(w, `{"code":0,"data":{"infos":[{"resCode":0}]}}`)
		case "/mall-merchant-order/merchant/order/list":
			if decodeBody(t, r)["pageIndex"] != float64(1) {
				t.Error("pageIndex")
			}
			fmt.Fprint(w, `{"code":0,"data":{"total":1,"orderBasicVOList":[{"orderId":"a"}]}}`)
		default:
			t.Error(r.URL.Path)
		}
	})
	s, ctx := c.Showcase(), context.Background()
	page, err := s.Items(ctx, "demo", Page{Number: 2})
	if err != nil || len(page.Items) != 1 || !strings.Contains(string(page.Items[0]), "9007199254740993") {
		t.Fatal(page, err)
	}
	if err = s.SetPinned(ctx, false, 5); err != nil {
		t.Fatal(err)
	}
	goods, err := s.Search(ctx, GoodsQuery{Keyword: "test & 搜索"})
	if err != nil {
		t.Fatal(err)
	}
	result, err := s.AddToCart(ctx, goods.Items...)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != 1008 || len(result.Infos) != 1 {
		t.Fatal(err)
	}
	job, err := s.Publish(ctx, goods.Items...)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.PublishResult(ctx, job); err != nil {
		t.Fatal(err)
	}
	if _, err = s.PublishResult(ctx, "../a"); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	orders, err := c.Shop().Orders(ctx, Page{})
	if err != nil || len(orders.Orders) != 1 {
		t.Fatal(err)
	}
}
