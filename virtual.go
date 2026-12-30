package upkit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

const CampusLearning int64 = 28718

type VirtualCategory struct {
	ID          int64   `json:"cateId"`
	PublishType int     `json:"publishType"`
	MinWarnYuan float64 `json:"minWarnPrice"`
	MaxWarnYuan float64 `json:"maxWarnPrice"`
	Limit       struct {
		MinFen *int64 `json:"minLimitPrice"`
		MaxFen *int64 `json:"maxLimitPrice"`
	} `json:"limitPrice"`
	AllFileTypes bool     `json:"allFileTypes"`
	Types        []string `json:"fileTypes"`
	Ratios       []string `json:"imgScaleOptions"`
	Attributes   []struct {
		ID       int64             `json:"attrId"`
		Name     string            `json:"attrName"`
		Required bool              `json:"isMust"`
		Values   []AttributeOption `json:"attrValues"`
	} `json:"attrs"`
}
type AttributeOption struct {
	ID     int64  `json:"attrValueId"`
	Name   string `json:"attrValueName"`
	Source int    `json:"source"`
}

func (s ShopService) VirtualCategory(ctx context.Context, id int64) (*VirtualCategory, error) {
	if id <= 0 {
		return nil, invalid("category ID")
	}
	cat, err := read[*VirtualCategory](ctx, s.c, request{base: merchant, path: merchantItems + "material/categoryAttr", body: map[string]int64{"cateId": id}})
	if err != nil {
		return nil, err
	}
	if cat == nil || cat.ID != id {
		return nil, ErrResponse
	}
	if cat.PublishType != 40 {
		return nil, invalid("category does not support finished digital goods")
	}
	return cat, nil
}

// VirtualProduct represents one downloadable SKU. PriceFen=10 means CNY 0.10.
// Images and Details contain URLs returned by UploadProductImage.
type VirtualProduct struct {
	CategoryID         int64
	Title, Description string
	PriceFen           int64
	Stock              int
	Images, Details    []string
	Files              []DeliveryFile
	// Attributes maps a category attribute ID to a single permitted value ID.
	// Usage defaults to 2580 (personal use) when the category supplies it.
	Attributes map[int64]int64
}

func validateImageURL(link string) bool {
	u, err := url.Parse(link)
	return err == nil && (u.Scheme == "https" || u.Scheme == "") && u.User == nil && strings.HasSuffix(u.Hostname(), ".hdslb.com") && u.Path != ""
}

func (p VirtualProduct) validate() error {
	if p.PriceFen < 1 || p.PriceFen > 99999999 || p.Stock < 1 || p.Stock > 99999999 {
		return invalid("price in fen or stock")
	}
	if p.CategoryID <= 0 || utf8.RuneCountInString(strings.TrimSpace(p.Title)) < 6 || strings.ContainsAny(p.Title, "<>\r\n") || utf8.RuneCountInString(p.Description) > 1000 {
		return invalid("category, title or description")
	}
	if len(p.Images) == 0 || len(p.Images) > 5 || len(p.Details) == 0 || len(p.Details) > 50 {
		return invalid("provide 1-5 main and 1-50 detail images")
	}
	for _, group := range [][]string{p.Images, p.Details} {
		for _, link := range group {
			if !validateImageURL(link) {
				return invalid("use a merchant image URL")
			}
		}
	}
	if len(p.Files) == 0 || len(p.Files) > 9 {
		return invalid("provide 1-9 delivery files")
	}
	seen := map[string]bool{}
	for _, file := range p.Files {
		if file.FileID == "" || file.Name == "" || file.Bytes <= 0 || file.Bytes > maxVirtualBytes || file.DownloadStatus != 1 || file.Extension == "" || seen[file.FileID] {
			return invalid("incomplete or duplicate delivery file")
		}
		seen[file.FileID] = true
	}
	return nil
}

func (p VirtualProduct) payload(cat *VirtualCategory) (map[string]any, error) {
	if err := p.validate(); err != nil {
		return nil, err
	}
	if cat.Limit.MinFen != nil && *cat.Limit.MinFen > 0 && p.PriceFen <= *cat.Limit.MinFen ||
		cat.Limit.MaxFen != nil && *cat.Limit.MaxFen > 0 && p.PriceFen >= *cat.Limit.MaxFen {
		return nil, invalid("category price limit")
	}
	if !cat.AllFileTypes {
		for _, f := range p.Files {
			allowed := false
			for _, kind := range cat.Types {
				if strings.EqualFold(strings.TrimPrefix(kind, "."), strings.TrimPrefix(f.Extension, ".")) {
					allowed = true
					break
				}
			}
			if !allowed {
				return nil, invalid("unsupported delivery extension")
			}
		}
	}
	attrs := []map[string]any{}
	matched := 0
	for _, attr := range cat.Attributes {
		id, ok := p.Attributes[attr.ID]
		if ok {
			matched++
		} else if attr.ID == 273 {
			id = 2580
		} else if !attr.Required {
			continue
		}
		var choice *AttributeOption
		for i := range attr.Values {
			if attr.Values[i].ID == id {
				choice = &attr.Values[i]
				break
			}
		}
		if choice == nil {
			return nil, invalid("select a value for " + attr.Name)
		}
		attrs = append(attrs, map[string]any{"attrId": attr.ID, "attrName": attr.Name, "itemsAttrValues": []AttributeOption{*choice}})
	}
	if matched != len(p.Attributes) {
		return nil, invalid("unknown category attribute")
	}
	var desc strings.Builder
	if p.Description != "" {
		desc.WriteString("<section>" + strings.ReplaceAll(html.EscapeString(p.Description), "\n", "<br>") + "</section>")
	}
	desc.WriteString("<p>")
	for _, u := range p.Details {
		desc.WriteString(`<img src="` + html.EscapeString(u) + `">`)
	}
	desc.WriteString("</p>")
	// The merchant web form takes decimal yuan while category bounds are in fen.
	sku := map[string]any{
		"price": fmt.Sprintf("%d.%02d", p.PriceFen/100, p.PriceFen%100),
		// The inventory ledger applies a delta, even on first publication.
		"stock": p.Stock, "spotStock": p.Stock, "zpEntityStockOffset": p.Stock,
		"saleType": 10, "specList": []any{},
		"attachmentList": p.Files, "img": "", "isNewSku": true,
		"ipRoleInfo": map[string]any{"ipRoleList": []any{}, "ipRightList": []any{}},
	}
	return map[string]any{
		"commitType": 2, "operateStatus": 1, "deployType": 1, "type": 0, "saleType": 10, "subSaleType": 102,
		"cateId": p.CategoryID, "name": p.Title, "brandId": 0, "brandName": "", "brief": "", "keywords": []string{},
		"itemsAttrs": attrs, "imageList": p.Images, "imgScale": "1:1", "mobileDesc": desc.String(),
		"skuList": []any{sku}, "specKeyList": []any{}, "isSpecHide": 1, "itemBizExtList": []any{},
		"itemsCommitmentTag": map[string]int{"supportReturn": 0, "deliveryTimeType": 0, "deliveryTimeValue": 24, "deliveryFeeType": 0, "delayRefund": 0, "insurancePolicy": 0},
		"restriction":        0, "restrictionPerOrder": 1, "forbidStatus": 1, "stockDeductMethod": 1,
		"upCommerce": 0, "fansPriceSwitch": 0, "commissionRatioList": []any{},
		"dynamicInfo": map[string]any{"syncDynamic": false, "dynamicDesc": ""},
	}, nil
}

// VirtualTask is the exact task reference returned by the merchant service.
// Persist it privately if polling is interrupted. Do not resubmit on timeouts.
type VirtualTask struct {
	ID        string `json:"taskId"`
	Reference Data   `json:"reference"`
}
type VirtualReceipt struct {
	Task   VirtualTask
	ItemID string
	Result Data
}

// SubmitVirtual starts real review with automatic listing after approval.
func (s ShopService) SubmitVirtual(ctx context.Context, p VirtualProduct) (*VirtualTask, error) {
	if err := p.validate(); err != nil {
		return nil, err
	}
	cat, err := s.VirtualCategory(ctx, p.CategoryID)
	if err != nil {
		return nil, err
	}
	body, err := p.payload(cat)
	if err != nil {
		return nil, err
	}
	return s.startMerchantTask(ctx, "items/add", body, true)
}

func (s ShopService) startMerchantTask(ctx context.Context, op string, body any, write bool) (*VirtualTask, error) {
	raw, err := read[Data](ctx, s.c, request{base: merchant, path: merchantItems + op + "Call", write: write, body: body})
	if err != nil {
		return nil, err
	}
	var id string
	if json.Unmarshal(raw, &id) != nil {
		var obj struct {
			ID string `json:"taskId"`
		}
		if json.Unmarshal(raw, &obj) == nil {
			id = obj.ID
		}
	}
	if id == "" {
		return nil, fmt.Errorf("%w: missing %s task ID, check products before retrying", ErrResponse, op)
	}
	return &VirtualTask{ID: id, Reference: raw}, nil
}

// WaitVirtual waits for submission processing, not final platform review.
func (s ShopService) WaitVirtual(ctx context.Context, task VirtualTask) (*VirtualReceipt, error) {
	raw, err := s.waitMerchantTask(ctx, "items/add", task)
	if err != nil {
		return nil, err
	}
	var response struct {
		ID json.Number `json:"itemsId"`
	}
	if json.Unmarshal(raw, &response) != nil || response.ID.String() == "" || response.ID.String() == "0" {
		return nil, fmt.Errorf("%w: check submitted product", ErrResponse)
	}
	return &VirtualReceipt{Task: task, ItemID: response.ID.String(), Result: raw}, nil
}

func (s ShopService) waitMerchantTask(ctx context.Context, op string, task VirtualTask) (Data, error) {
	if task.ID == "" || !json.Valid(task.Reference) {
		return nil, invalid("task reference")
	}
	ctx, cancel := context.WithTimeout(ctx, 9*time.Minute)
	defer cancel()
	for {
		raw, err := read[Data](ctx, s.c, request{base: merchant, path: merchantItems + op + "Back", body: task.Reference})
		if err == nil {
			return raw, nil
		}
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.Code != 1 {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// PublishVirtualBatch validates the entire batch before any submission.
// It stops at the first failure and returns earlier receipts plus any pending task.
// A nonempty ItemID means submission was accepted, not that the product is on sale.
func (s ShopService) PublishVirtualBatch(ctx context.Context, products []VirtualProduct) ([]VirtualReceipt, error) {
	if len(products) == 0 {
		return nil, invalid("empty batch")
	}
	seen := map[string]bool{}
	cats := map[int64]*VirtualCategory{}
	bodies := make([]map[string]any, len(products))
	for i, p := range products {
		title := strings.TrimSpace(p.Title)
		if seen[title] {
			return nil, invalid("duplicate product title")
		}
		seen[title] = true
		if err := p.validate(); err != nil {
			return nil, fmt.Errorf("product %d: %w", i+1, err)
		}
		var err error
		if cats[p.CategoryID] == nil {
			cats[p.CategoryID], err = s.VirtualCategory(ctx, p.CategoryID)
			if err != nil {
				return nil, err
			}
		}
		bodies[i], err = p.payload(cats[p.CategoryID])
		if err != nil {
			return nil, fmt.Errorf("product %d: %w", i+1, err)
		}
	}
	var sent []VirtualReceipt
	for i, body := range bodies {
		task, err := s.startMerchantTask(ctx, "items/add", body, true)
		if err != nil {
			return sent, fmt.Errorf("submit product %d: %w", i+1, err)
		}
		result, err := s.WaitVirtual(ctx, *task)
		if err != nil {
			return append(sent, VirtualReceipt{Task: *task}), fmt.Errorf("check product %d: %w", i+1, err)
		}
		sent = append(sent, *result)
	}
	return sent, nil
}
