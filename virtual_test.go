package upkit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

const campusResponse = `{"code":0,"data":{"cateId":28718,"publishType":40,"allFileTypes":true,"minWarnPrice":2,"attrs":[{"attrId":273,"isMust":true,"attrName":"使用范围","attrValues":[{"attrValueId":2580,"attrValueName":"个人使用","source":1}]}]}}`

func productFixture() VirtualProduct {
	return VirtualProduct{CategoryID: CampusLearning, Title: "考研真题选录示例", PriceFen: 10, Stock: 1,
		Images: []string{"//i0.hdslb.com/test.png"}, Details: []string{"//i0.hdslb.com/detail.jpg"},
		Files: []DeliveryFile{{FileID: "file1", DownloadStatus: 1, Name: "sample.zip", Extension: ".zip", Bytes: 5000, Size: "5K"}}}
}
func TestVirtualBatch(t *testing.T) {
	var submit, queries atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "shop.bilibili.com" || r.Method != "POST" {
			t.Error("wrong target")
		}
		switch r.URL.Path {
		case merchantItems + "material/categoryAttr":
			fmt.Fprint(w, campusResponse)
		case merchantItems + "items/addCall":
			data := decodeBody(t, r)
			if data["commitType"] != 2.0 || data["operateStatus"] != 1.0 || data["subSaleType"] != 102.0 || data["saleType"] != 10.0 || data["dynamicInfo"].(map[string]any)["syncDynamic"] != false {
				t.Error("wrong sale mode")
			}
			sku := data["skuList"].([]any)[0].(map[string]any)
			if sku["price"] != "0.10" || sku["stock"] != 1.0 || sku["spotStock"] != 1.0 || sku["zpEntityStockOffset"] != 1.0 {
				t.Error("price or inventory")
			}
			f := sku["attachmentList"].([]any)[0].(map[string]any)
			if f["downloadStatus"] != 1.0 || f["fileId"] != "file1" {
				t.Error("delivery missing")
			}
			fmt.Fprintf(w, `{"code":0,"data":{"taskId":"t%d"}}`, submit.Add(1))
		case merchantItems + "items/addBack":
			switch queries.Add(1) {
			case 1:
				fmt.Fprint(w, `{"code":1,"message":"pending"}`)
			case 2:
				fmt.Fprint(w, `{"code":0,"data":{"itemsId":"1234"}}`)
			default:
				fmt.Fprint(w, `{"code":80205028,"message":"failed"}`)
			}
		default:
			t.Error(r.URL.Path)
		}
	})
	ctx := context.Background()
	p := productFixture()
	second := p
	second.Title += "第二份"
	bad := p
	bad.Title += "无附件"
	bad.Files = nil
	if _, err := c.Shop().PublishVirtualBatch(ctx, []VirtualProduct{p, bad}); !errors.Is(err, ErrInvalid) || submit.Load() != 0 {
		t.Fatal("partial invalid batch")
	}
	if _, err := c.Shop().PublishVirtualBatch(ctx, []VirtualProduct{p, p}); !errors.Is(err, ErrInvalid) || submit.Load() != 0 {
		t.Fatal("duplicate submission")
	}
	got, err := c.Shop().PublishVirtualBatch(ctx, []VirtualProduct{p, second, thirdProduct(p)})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != 80205028 || submit.Load() != 2 || len(got) != 2 || got[0].ItemID != "1234" || got[1].Task.ID != "t2" || got[1].ItemID != "" {
		t.Fatal(got, err)
	}
}
func thirdProduct(p VirtualProduct) VirtualProduct { p.Title += "第三份"; return p }

func TestMerchantInventory(t *testing.T) {
	var writes atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		b := decodeBody(t, r)
		switch r.URL.Path {
		case merchantItems + "items/infoCall":
			if b["itemsId"] != 42.0 {
				t.Error("item ID")
			}
			fmt.Fprint(w, `{"code":0,"data":{"taskId":"read"}}`)
		case merchantItems + "items/infoBack":
			if b["taskId"] != "read" {
				t.Error("read task")
			}
			fmt.Fprint(w, `{"code":0,"data":{"itemsId":42,"status":1,"isCheck":3,"saleType":10,"subSaleType":102,"skuList":[{"skuId":4000000000,"stock":1,"price":0.1,"attachmentList":[{"rawFileSize":"2000","effective":true,"downloadStatus":1}]}]}}`)
		case merchantItems + "itemsSku/batchUpdateItemsSkuCall":
			writes.Add(1)
			row := b["updateItemsSkuList"].([]any)[0].(map[string]any)
			if row["itemsId"] != 42.0 || row["skuId"] != 4000000000.0 || row["zpEntityStockOffset"] != 1.0 || len(row) != 3 {
				t.Error("stock adjustment")
			}
			fmt.Fprint(w, `{"code":0,"data":{"taskId":"update"}}`)
		case merchantItems + "itemsSku/batchUpdateItemsSkuBack":
			if b["taskId"] != "update" {
				t.Error("stock task")
			}
			if writes.Load() == 1 {
				fmt.Fprint(w, `{"code":0,"data":[]}`)
			} else {
				fmt.Fprint(w, `{"code":0,"data":[{"itemsId":42,"errMsg":"locked"}]}`)
			}
		default:
			t.Error(r.URL.Path)
		}
	})
	s := c.Shop()
	ctx := context.Background()
	v, err := s.VirtualItem(ctx, 42)
	if err != nil || v.Review != 3 || v.Status != 1 || len(v.SKUs) != 1 {
		t.Fatal(v, err)
	}
	k := v.SKUs[0]
	if k.PriceYuan.String() != "0.1" || k.Stock != 1 || len(k.Files) != 1 || !k.Files[0].Effective || k.Files[0].Bytes.String() != "2000" || k.Files[0].DownloadStatus != 1 {
		t.Fatal(k)
	}
	if !errors.Is(s.AdjustStock(ctx, 42, k.ID, 0), ErrInvalid) || writes.Load() != 0 {
		t.Fatal("invalid delta")
	}
	for _, input := range [][3]int64{
		{k.ID, 0, 1}, {k.ID, 5, 4}, {k.ID, 1, 100000000}, {99, 2, 3},
	} {
		if _, err := s.ReplenishVirtual(ctx, 42, input[0], int(input[1]), int(input[2])); !errors.Is(err, ErrInvalid) {
			t.Fatal("invalid replenishment", input, err)
		}
	}
	if delta, err := s.ReplenishVirtual(ctx, 42, k.ID, 1, 9999); err != nil || delta != 0 || writes.Load() != 0 {
		t.Fatal("must not replenish at threshold", delta, err)
	}
	if delta, err := s.ReplenishVirtual(ctx, 42, k.ID, 2, 2); err != nil || delta != 1 {
		t.Fatal(delta, err)
	}
	if err = s.AdjustStock(ctx, 42, k.ID, 1); err == nil || writes.Load() != 2 {
		t.Fatal("failure or duplicate write")
	}
}

func TestVirtualSKURejectsUnknownStock(t *testing.T) {
	for _, raw := range []string{`{"skuId":42}`, `{"skuId":42,"stock":null}`, `{"skuId":42,"stock":-1}`} {
		var sku VirtualSKU
		if err := json.Unmarshal([]byte(raw), &sku); !errors.Is(err, ErrResponse) {
			t.Fatal(raw, err)
		}
	}
}

func TestReplenishRequiresSaleAndDelivery(t *testing.T) {
	for _, test := range []struct {
		status, review, download int
		effective                bool
	}{
		{0, 3, 1, true}, {1, 1, 1, true}, {1, 3, 0, true}, {1, 3, 1, false},
	} {
		c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case merchantItems + "items/infoCall":
				fmt.Fprint(w, `{"code":0,"data":{"taskId":"read"}}`)
			case merchantItems + "items/infoBack":
				fmt.Fprintf(w, `{"code":0,"data":{"itemsId":42,"status":%d,"isCheck":%d,"saleType":10,"subSaleType":102,"skuList":[{"skuId":9,"stock":0,"attachmentList":[{"effective":%t,"downloadStatus":%d}]}]}}`, test.status, test.review, test.effective, test.download)
			default:
				t.Error("unexpected write", r.URL.Path)
			}
		})
		if delta, err := c.Shop().ReplenishVirtual(context.Background(), 42, 9, 100, 9999); delta != 0 || !errors.Is(err, ErrInvalid) {
			t.Fatal(test, delta, err)
		}
	}
}

func TestVirtualReceiptMissingID(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":0,"data":{}}`)
	})
	_, err := c.Shop().WaitVirtual(context.Background(), VirtualTask{ID: "a", Reference: Data(`{"taskId":"a"}`)})
	if !errors.Is(err, ErrResponse) {
		t.Fatal(err)
	}
}

func TestMerchantImage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "image.png")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = png.Encode(f, image.NewRGBA(image.Rect(0, 0, 640, 800))); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != portalFiles+"image/upload" {
			t.Error(r.URL.Path)
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			return
		}
		defer file.Close()
		cfg, format, err := image.DecodeConfig(file)
		if err != nil || cfg.Width != 800 || cfg.Height != 800 || format != "jpeg" {
			t.Error(cfg, err)
		}
		fmt.Fprint(w, `{"code":0,"data":{"url":"//i0.hdslb.com/main.jpeg"}}`)
	})
	if link, err := c.Shop().UploadProductImage(context.Background(), path, true); err != nil || link != "//i0.hdslb.com/main.jpeg" {
		t.Fatal(link, err)
	}
}

func TestDeliveryUpload(t *testing.T) {
	for _, size := range []int{555, partBytes + 15} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			var received atomic.Int64
			c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case merchantItems + "one/shop/query-shop-info":
					fmt.Fprint(w, `{"code":0,"data":{"merchantId":12}}`)
				case bossFiles + "upload-id/create":
					b := decodeBody(t, r)
					if b["folderName"] != "12" || b["bucketType"] != 3.0 {
						t.Error("invalid upload parameters")
					}
					fmt.Fprint(w, `{"code":0,"data":{"bossKey":"private","uploadID":"tx"}}`)
				case bossFiles + "direct/upload", bossFiles + "multipart/upload":
					f, _, err := r.FormFile("file")
					if err != nil {
						t.Error(err)
						return
					}
					defer f.Close()
					count, err := io.Copy(io.Discard, f)
					if err != nil {
						t.Error(err)
					}
					if count > partBytes || r.FormValue("bucketType") != "3" || r.FormValue("bossKey") != "private" {
						t.Error("invalid part")
					}
					received.Add(count)
					if size <= partBytes {
						fmt.Fprint(w, `{"code":0,"data":{"bossKey":"uploaded"}}`)
						return
					}
					fmt.Fprintf(w, `{"code":0,"data":{"completedPartDTO":{"partNumber":%s}}}`, r.FormValue("partNumber"))
				case bossFiles + "multipart/complete":
					var req struct{ CompletedPartList []struct{ PartNumber int } }
					if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.CompletedPartList) != 2 || req.CompletedPartList[1].PartNumber != 2 {
						t.Error("missing receipts")
					}
					fmt.Fprint(w, `{"code":0,"data":{"bossKey":"uploaded"}}`)
				default:
					t.Error(r.URL.Path)
				}
			})
			path := filepath.Join(t.TempDir(), "a.zip")
			if err := os.WriteFile(path, make([]byte, size), 0600); err != nil {
				t.Fatal(err)
			}
			f, err := c.Shop().UploadDeliveryFile(context.Background(), path, nil)
			if err != nil || f.FileID != "uploaded" || f.Bytes != received.Load() || f.Bytes != int64(size) || f.DownloadStatus != 1 {
				t.Fatal(f, err)
			}
		})
	}
}
