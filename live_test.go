package upkit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestLiveReads(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("unexpected write")
		}
		if r.URL.Path == navPath {
			fmt.Fprint(w, `{"code":0,"data":{"mid":88,"isLogin":true}}`)
			return
		}
		if r.Host != "api.live.bilibili.com" || r.Header.Get("Origin") != liveCenter {
			t.Error("unexpected target")
		}
		q := r.URL.Query()
		switch r.URL.Path {
		case "/room/v1/Room/getRoomInfoOld":
			if q.Get("mid") == "99" {
				fmt.Fprint(w, `{"code":0,"data":{"roomStatus":0}}`)
				return
			}
			fmt.Fprint(w, `{"code":0,"data":{"roomStatus":1,"roomid":42}}`)
		case "/room/v1/Room/get_info":
			if q.Get("room_id") != "42" {
				t.Error("room id")
			}
			fmt.Fprint(w, `{"code":0,"data":{"room_id":42,"uid":88,"title":"公开标题"}}`)
		case preLive + "PreLive":
			if q.Get("platform") != "web" || q.Get("mobi_app") != "web" || q.Get("build") != "1" {
				t.Error("platform")
			}
			fmt.Fprint(w, `{"code":0,"data":{"title":"新标题","audit_info":{"audit_title_status":1},"cover":{"auditStatus":0}}}`)
		case preLive + "GetAreaListForLive":
			fmt.Fprint(w, `{"code":0,"data":{"area_v1_info":[{"id":1,"list":[{"id":"2","parent_id":"1"}]}]}}`)
		case preLive + "GetCoverHistory":
			fmt.Fprint(w, `{"code":0,"data":{"cover_history":[{"cover_id":999,"cover_url":"//i0.hdslb.com/bfs/live/example.jpg"}]}}`)
		case blink + "index/getRoomNews":
			if q.Get("uid") != "88" || q.Get("room_id") != "42" {
				t.Error("announcement")
			}
			fmt.Fprint(w, `{"code":0,"data":{"content":"公告"}}`)
		case blink + "liveTagService/GetLiveTags":
			fmt.Fprint(w, `{"code":0,"data":{"tags":[{"tag_id":"33","tag_content":"Go"}]}}`)
		default:
			t.Error(r.URL.Path)
		}
	})
	s, ctx := c.Live(), context.Background()
	room, e := s.MyRoom(ctx)
	if e != nil || room.Title != "公开标题" {
		t.Fatal(room, e)
	}
	if _, e = s.RoomByUID(ctx, 99); !errors.Is(e, ErrNoLiveRoom) {
		t.Fatal(e)
	}
	if _, e = s.RoomByUID(ctx, 100); !errors.Is(e, ErrResponse) {
		t.Fatal(e)
	}
	info, e := s.PreLive(ctx)
	if e != nil || info.Title != "新标题" || info.Audit.Status != 1 {
		t.Fatal(info, e)
	}
	areas, e := s.Areas(ctx)
	if e != nil || len(areas) != 1 || areas[0].Areas[0].ID != 2 {
		t.Fatal(areas, e)
	}
	hist, e := s.CoverHistory(ctx)
	if e != nil || len(hist) != 1 || hist[0].ID != 999 {
		t.Fatal(hist, e)
	}
	ann, e := s.Announcement(ctx, room.RoomID, room.UID)
	if e != nil || ann.Content != "公告" {
		t.Fatal(ann, e)
	}
	tags, e := s.Tags(ctx)
	if e != nil || len(tags) != 1 || tags[0].ID.String() != "33" {
		t.Fatal(tags, e)
	}
}

func TestLiveEdits(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		path string
		form url.Values
		call func(LiveService) error
	}{
		{preLive + "UpdatePreLiveInfo", url.Values{"title": {"一起写 Go & C++"}, "room_id": {"42"}, "platform": {"pc"}, "mobi_app": {"pc"}, "build": {"1"}}, func(s LiveService) error { return s.SetTitle(ctx, 42, "一起写 Go & C++") }},
		{"/room/v1/Room/update", url.Values{"description": {"&简介"}, "room_id": {"42"}}, func(s LiveService) error { return s.SetDescription(ctx, 42, "&简介") }},
		{blink + "index/updateRoomNews", url.Values{"content": {""}, "room_id": {"42"}, "uid": {"88"}}, func(s LiveService) error { return s.SetAnnouncement(ctx, 42, 88, "") }},
		{blink + "liveTagService/AddLiveTag", url.Values{"tag_content": {"学习"}}, func(s LiveService) error { return s.AddTag(ctx, "学习") }},
		{blink + "liveTagService/DeleteLiveTag", url.Values{"tag_id": {"11"}}, func(s LiveService) error { return s.RemoveTag(ctx, 11) }},
		{"/xlive/app-blink/v2/room/AnchorChangeRoomArea", url.Values{"area_id": {"22"}, "room_id": {"42"}, "platform": {"pc"}}, func(s LiveService) error { return s.ChangeArea(ctx, 42, 22) }},
	} {
		t.Run(tc.path, func(t *testing.T) {
			tc.form.Set("csrf", "test-csrf")
			tc.form.Set("csrf_token", "test-csrf")
			c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != tc.path || r.Host != "api.live.bilibili.com" || r.ParseForm() != nil || r.PostForm.Encode() != tc.form.Encode() || r.URL.RawQuery != "" {
					t.Errorf("unexpected request %s %v", r.URL.Path, r.PostForm)
				}
				fmt.Fprint(w, `{"code":0}`)
			})
			if e := tc.call(c.Live()); e != nil {
				t.Fatal(e)
			}
		})
	}
}

func TestLiveCoverSubmission(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "cover.png")
	f, e := os.Create(path)
	if e != nil {
		t.Fatal(e)
	}
	src := image.NewRGBA(image.Rect(0, 0, 320, 180))
	for y := 0; y < 180; y++ {
		for x := 0; x < 320; x++ {
			src.SetRGBA(x, y, color.RGBA{255, 0, 0, 255})
		}
	}
	if e = png.Encode(f, src); e != nil {
		t.Fatal(e)
	}
	if e = f.Close(); e != nil {
		t.Fatal(e)
	}
	var uploads, edits atomic.Int32
	const link = "https://i0.hdslb.com/bfs/live/new_room_cover/test.jpg"
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			t.Error("method")
		}
		switch r.URL.Path {
		case "/x/upload/web/image":
			uploads.Add(1)
			if r.Host != "api.bilibili.com" || r.URL.Query().Get("csrf") != "test-csrf" || r.FormValue("bucket") != "live" || r.FormValue("dir") != "new_room_cover" {
				t.Error("upload fields")
			}
			img, head, err := r.FormFile("file")
			if err != nil {
				t.Error(err)
				return
			}
			defer img.Close()
			b, err := jpeg.Decode(img)
			if err != nil || head.Header.Get("Content-Type") != "image/jpeg" || b.Bounds() != image.Rect(0, 0, 720, 540) {
				t.Error("cover image")
				return
			}
			_, green, _, _ := b.At(360, 270).RGBA()
			_, pad, _, _ := b.At(360, 5).RGBA()
			if green > 1000 || pad < 64000 {
				t.Error("wrong padding")
			}
			fmt.Fprintf(w, `{"code":0,"data":{"location":%q}}`, link)
		case preLive + "UpdatePreLiveInfo":
			if r.Host != "api.live.bilibili.com" || r.FormValue("cover") != link || r.FormValue("csrf_token") != "test-csrf" || r.FormValue("csrf") != "test-csrf" || r.Form.Has("title") || r.FormValue("liveDirectionType") != "1" || r.FormValue("platform") != "web" {
				t.Error("cover fields")
			}
			if edits.Add(1) == 1 {
				fmt.Fprint(w, `{"code":-400,"message":"pending"}`)
				return
			}
			fmt.Fprint(w, `{"code":0,"data":{}}`)
		default:
			t.Error(r.URL.Path)
		}
	})
	got, e := c.Live().SetCoverFile(ctx, path)
	var a *APIError
	if !errors.As(e, &a) || a.Code != -400 || got != link || edits.Load() != 1 {
		t.Fatal(got, e)
	}
	if e = c.Live().SetCover(ctx, got); e != nil || uploads.Load() != 1 || edits.Load() != 2 {
		t.Fatal(e)
	}
}

func TestLiveInvalid(t *testing.T) {
	ctx := context.Background()
	c, e := New("SESSDATA=ok", testServer(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected request") }))
	if e != nil {
		t.Fatal(e)
	}
	s := c.Live()
	if e = s.SetTitle(ctx, 1, "标题"); !errors.Is(e, ErrCSRF) {
		t.Fatal(e)
	}
	for _, e := range []error{s.SetTitle(ctx, 1, "  "), s.SetTitle(ctx, 1, strings.Repeat("🚀", 16)), s.SetCover(ctx, "https://example.com/bfs/live/1.jpg"), s.AddTag(ctx, "a,b"), s.SetAnnouncement(ctx, 1, 2, strings.Repeat("中", 61)), s.ChangeArea(ctx, 1, 0)} {
		if !errors.Is(e, ErrInvalid) {
			t.Fatal(e)
		}
	}
}

func TestBroadcast(t *testing.T) {
	ctx := context.Background()
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == navPath {
			fmt.Fprintf(w, `{"code":0,"data":{"wbi_img":{"img_url":"https://i0.hdslb.com/%s.png","sub_url":"https://i0.hdslb.com/%s.png"}}}`, strings.Repeat("a", 32), strings.Repeat("b", 32))
			return
		}
		if r.Method != "POST" || r.FormValue("csrf") != "test-csrf" || r.FormValue("csrf_token") != "test-csrf" {
			t.Error("POST or csrf")
		}
		switch r.URL.Path {
		case blink + "streaming/WebLiveCenterStartLive":
			q := r.URL.Query()
			if q.Get("room_id") != "42" || q.Get("area_v2") != "8" || q.Get("w_rid") == "" || q.Get("wts") == "" || q.Get("backup_stream") != "0" {
				t.Error("start")
			}
			fmt.Fprint(w, `{"code":0,"data":{"status":"LIVE"}}`)
		case "/room/v1/Room/stopLive":
			if r.PostForm.Get("room_id") != "42" {
				t.Error("stop")
			}
			fmt.Fprint(w, `{"code":0,"data":{"status":"PREPARING"}}`)
		case blink + "live/FetchWebUpStreamAddr":
			if r.Form.Has("reset_key") {
				t.Error("unexpected key reset")
			}
			fmt.Fprint(w, `{"code":0,"data":{"addr":{"addr":"rtmp://example.org","code":"key-abc"}}}`)
		default:
			t.Error(r.URL.Path)
		}
	})
	s := c.Live()
	a, e := s.Start(ctx, 42, 8)
	if e != nil || a.Status != "LIVE" {
		t.Fatal(a, e)
	}
	st, e := s.Stream(ctx)
	if e != nil || st.Key != "key-abc" {
		t.Fatal(e)
	}
	b, _ := json.Marshal(st)
	if string(b) != "{}" || strings.Contains(fmt.Sprintf("%v %+v %#v", st, *st, st), st.Key) {
		t.Fatal("stream exposed")
	}
	end, e := s.Stop(ctx, 42)
	if e != nil || end.Status != "PREPARING" {
		t.Fatal(e)
	}
}
