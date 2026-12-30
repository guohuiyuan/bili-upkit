package upkit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

const ticketBody = `{"OK":1,"auth":"temporary","biz_id":123,"endpoint":"//upos-test.bilivideo.com","upos_uri":"upos://ugcfx/bup/asset.mp4","chunk_size":3}`

func TestPublishWorkflow(t *testing.T) {
	var submitted atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Host == "upos-test.bilivideo.com" {
			if r.Header.Get("Cookie") != "" || r.Header.Get("X-Upos-Auth") != "temporary" {
				t.Error("invalid UPOS credentials")
			}
			if r.URL.Path != "/ugcfx/bup/asset.mp4" {
				t.Error("bad target")
			}
			switch {
			case q.Has("uploads"):
				if q.Get("filesize") != "5" || q.Get("partsize") != "3" || r.Method != "POST" {
					t.Error("init")
				}
				fmt.Fprint(w, `{"upload_id":"txn"}`)
			case r.Method == "PUT":
				chunk, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
				}
				actual := strings.Join([]string{q.Get("partNumber"), q.Get("chunk"), q.Get("chunks"), q.Get("start"), q.Get("end"), q.Get("size"), string(chunk)}, "/")
				switch actual {
				case "1/0/2/0/3/3/abc":
					fmt.Fprint(w, "MULTIPART_PUT_SUCCESS")
				case "2/1/2/3/5/2/de":
					w.Header().Set("ETag", `"second"`)
				default:
					t.Error(actual)
				}
			case r.Method == "POST" && q.Get("uploadId") == "txn":
				var b struct{ Parts []chunkReceipt }
				if json.NewDecoder(r.Body).Decode(&b) != nil || len(b.Parts) != 2 || b.Parts[0].Tag != "900150983cd24fb0d6963f7d28e17f72" || b.Parts[1].Tag != "second" {
					t.Error("finish")
				}
				fmt.Fprint(w, `{"OK":1,"key":"/ugcfx/bup/asset.mp4"}`)
			default:
				t.Error("unexpected UPOS request")
			}
			return
		}
		if r.Host != "member.bilibili.com" || r.Header.Get("Cookie") == "" {
			t.Error("member auth")
		}
		switch r.URL.Path {
		case "/preupload":
			if q.Get("buvid") != "device" || q.Get("size") != "5" {
				t.Error("preupload")
			}
			fmt.Fprint(w, ticketBody)
		case "/x/vu/web/cover/up":
			if !strings.HasPrefix(r.FormValue("cover"), "data:image/png;base64,") || r.FormValue("csrf") != "test-csrf" {
				t.Error("cover")
			}
			fmt.Fprint(w, `{"code":0,"data":{"url":"https://example.com/cover.png"}}`)
		case "/x/vu/web/add/v3", "/x/vu/web/edit":
			submitted.Add(1)
			body := decodeBody(t, r)
			if q.Get("csrf") != "test-csrf" || body["csrf"] != "test-csrf" || body["tag"] != "demo,go" || body["title"] != "demo" || body["cover"] != "https://example.com/cover.png" {
				t.Error("submission payload")
			}
			if strings.HasSuffix(r.URL.Path, "edit") {
				if body["aid"] != float64(1234) {
					t.Error("edit missing aid")
				}
				fmt.Fprint(w, `{"code":0,"data":null}`)
			} else {
				fmt.Fprint(w, `{"code":0,"data":{"aid":1234,"bvid":"BV1xx411c7mD"}}`)
			}
		default:
			t.Error("unexpected path", r.URL.Path)
		}
	})
	s, ctx := c.Creator(), context.Background()
	var sent []int64
	upload, err := s.Upload(ctx, "demo.mp4", 5, strings.NewReader("abcde"), func(n, total int64) { sent = append(sent, n) })
	if err != nil || upload.CID != 123 || upload.Filename != "asset" || fmt.Sprint(sent) != "[3 5]" {
		t.Fatal(upload, sent, err)
	}
	cover, err := s.UploadCover(ctx, []byte("\x89PNG\r\n\x1a\n"))
	if err != nil || submitted.Load() != 0 {
		t.Fatal(err)
	}
	in := Submission{Title: "demo", Videos: []SubmissionPart{upload.Part("demo")}, Category: 1, Copyright: 1, Tags: []string{"demo", "go"}, Cover: cover}
	receipt, err := s.Submit(ctx, in)
	if err != nil || receipt.AID != 1234 {
		t.Fatal(receipt, err)
	}
	if _, err = s.Edit(ctx, receipt.AID, in); err != nil {
		t.Fatal(err)
	}
	in.Videos[0].Filename = "original.mp4"
	if _, err = s.Submit(ctx, in); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if submitted.Load() != 2 {
		t.Fatal("unexpected write count")
	}
}

func TestUploadStopsOnFailure(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		requests     int
		want         error
	}{
		{"short input", "a", 2, io.ErrUnexpectedEOF},
		{"rejected chunk", "abc", 3, ErrResponse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch calls.Add(1) {
				case 1:
					fmt.Fprint(w, ticketBody)
				case 2:
					fmt.Fprint(w, `{"upload_id":"txn"}`)
				case 3:
					fmt.Fprint(w, "ERROR")
				default:
					t.Error("unexpected retry or commit")
				}
			})
			_, err := c.Creator().Upload(context.Background(), "x.mp4", 3, strings.NewReader(tc.source), nil)
			if !errors.Is(err, tc.want) || int(calls.Load()) != tc.requests {
				t.Fatal(err, calls.Load())
			}
		})
	}
	for _, endpoint := range []string{"//upos-test.bilivideo.com.evil.test", "//localhost", "http://upos-test.bilivideo.com", "https://example.com@upos-test.bilivideo.com"} {
		if _, err := (uploadTicket{Endpoint: endpoint, URI: "upos://file.mp4"}).target(); !errors.Is(err, ErrResponse) {
			t.Fatal(endpoint)
		}
	}
}
