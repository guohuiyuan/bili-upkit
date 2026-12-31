package main

import (
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	up "github.com/guohuiyuan/bili-upkit"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestLivePreviewAndApply(t *testing.T) {
	var edits []string
	c, err := up.New("SESSDATA=fake; bili_jct=dummy", up.WithTransport(transport(func(r *http.Request) (*http.Response, error) {
		var data string
		switch r.URL.Path {
		case "/x/web-interface/nav":
			data = `{"mid":22,"isLogin":true}`
		case "/room/v1/Room/getRoomInfoOld":
			data = `{"roomid":66}`
		case "/room/v1/Room/get_info":
			data = `{"room_id":66,"uid":22}`
		case "/xlive/app-blink/v1/preLive/PreLive":
			data = `{"title":"old"}`
		case "/x/upload/web/image":
			edits = append(edits, "upload")
			data = `{"location":"https://i0.hdslb.com/bfs/live/new_room_cover/image.jpg"}`
		case "/xlive/app-blink/v1/preLive/UpdatePreLiveInfo":
			if r.FormValue("title") == "学习直播" {
				edits = append(edits, "title")
			} else if r.FormValue("cover") != "" {
				edits = append(edits, "cover")
			} else {
				t.Error("empty edit")
			}
			data = "{}"
		default:
			t.Fatalf("unexpected request %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"code":0,"data":%s}`, data)))}, nil
	})))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	cover := filepath.Join(t.TempDir(), "cover.jpg")
	if err = edit(ctx, c.Live(), "学习直播", cover, true); err == nil || len(edits) > 0 {
		t.Fatal("partial edit")
	}
	f, err := os.Create(cover)
	if err != nil {
		t.Fatal(err)
	}
	if err = jpeg.Encode(f, image.NewRGBA(image.Rect(0, 0, 720, 540)), nil); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	if err = edit(ctx, c.Live(), "学习直播", cover, false); err != nil || len(edits) > 0 {
		t.Fatal(err, edits)
	}
	if err = edit(ctx, c.Live(), "学习直播", cover, true); err != nil || strings.Join(edits, ",") != "title,upload,cover" {
		t.Fatal(err, edits)
	}
}
