package upkit

import (
	"context"
	"net/url"
	"strconv"
	"strings"
)

const (
	windowBase = "/community-hub/small_shop_b"
	cbp        = "/mall-cbp"
)

// ShowcaseInfo is the UP's public-facing small shop configuration.
type ShowcaseInfo struct {
	Name    string `json:"smallShopName"`
	Face    string `json:"smallShopFace"`
	Intro   string `json:"briefIntro"`
	Notice  Data   `json:"notice"`
	Modules Data   `json:"modules"`
}
type Goods struct {
	ItemID           string  `json:"itemId"`
	OuterID          string  `json:"outerId"`
	SourceType       int     `json:"sourceType"`
	Name             string  `json:"goodsName"`
	Image            string  `json:"mainImgUrl"`
	JumpURL          string  `json:"jumpUrl"`
	ShopName         string  `json:"shopName"`
	Price            float64 `json:"price"`
	AfterCouponPrice float64 `json:"afterCouponPrice"`
	CommissionRate   float64 `json:"commissionRate"`
	CommissionFee    float64 `json:"commissionFee"`
	InCart           int     `json:"inSelectionCarState"`
}
type GoodsPage struct {
	Number int     `json:"page"`
	Total  int     `json:"total_count"`
	Items  []Goods `json:"data"`
}

// ListPage retains each merchant or showcase row without losing precision on IDs.
type ListPage struct {
	Total int    `json:"total"`
	Items []Data `json:"list"`
}
type OrderPage struct {
	Total  int    `json:"total"`
	Orders []Data `json:"orderBasicVOList"`
}

func (s ShowcaseService) Info(ctx context.Context) (*ShowcaseInfo, error) {
	return read[*ShowcaseInfo](ctx, s.c, request{base: mall, path: windowBase + "/config/info", query: url.Values{"scene": {"2"}}})
}
func (s ShowcaseService) Decoration(ctx context.Context) (Data, error) {
	return read[Data](ctx, s.c, request{base: mall, path: windowBase + "/decorate/info"})
}

// Account includes showcase_state and the permissions for different placements.
func (s ShowcaseService) Account(ctx context.Context) (Data, error) {
	return read[Data](ctx, s.c, request{base: mall, path: cbp + "/api/up/auth/up_info"})
}

type ShowcaseSettings struct {
	AutoListSelected int `json:"openSellAutoShelveWindow"`
	AutoListOwn      int `json:"selfSellAutoShelveWindow"`
	AdAgreement      int `json:"adAgreementState"`
}

func (s ShowcaseService) Settings(ctx context.Context) (*ShowcaseSettings, error) {
	return read[*ShowcaseSettings](ctx, s.c, request{base: mall, path: cbp + "/api/up/auth/setting_info"})
}

type CandidateVideo struct {
	AID          string `json:"avid"`
	BVID         string `json:"bvId"`
	Title        string `json:"title"`
	Views        int64  `json:"play"`
	Configurable int    `json:"configurable"`
	Reason       string `json:"configurableMsg"`
}

// Candidates lists videos without placements. Check Configurable and Reason per video.
func (s ShowcaseService) Candidates(ctx context.Context) ([]CandidateVideo, error) {
	return read[[]CandidateVideo](ctx, s.c, request{base: mall, path: cbp + "/web/content/video/queryNoCmcVideos"})
}

// PromotedVideos returns the videos linked to goods in the creator's campaign workspace.
func (s ShowcaseService) PromotedVideos(ctx context.Context, p Page) ([]Data, error) {
	n, size, err := p.values()
	if err != nil {
		return nil, err
	}
	q := url.Values{"page": {strconv.Itoa(n)}, "size": {strconv.Itoa(size)}}
	return read[[]Data](ctx, s.c, request{base: mall, path: cbp + "/web/content/video/queryCmcVideosWithGoods", query: q})
}
func (s ShowcaseService) Categories(ctx context.Context) (Data, error) {
	return read[Data](ctx, s.c, request{base: mall, path: cbp + "/web/cmc/goods/categories"})
}
func (s ShowcaseService) Items(ctx context.Context, keyword string, p Page) (*ListPage, error) {
	n, size, err := p.values()
	if err != nil {
		return nil, err
	}
	return read[*ListPage](ctx, s.c, request{base: mall, path: windowBase + "/items/query", body: map[string]any{
		"pageNo": n, "pageSize": size, "itemsName": keyword,
	}})
}

type GoodsQuery struct {
	Page
	Keyword string
	Sources []int
	Sort    int
}

func (s ShowcaseService) Search(ctx context.Context, filter GoodsQuery) (*GoodsPage, error) {
	n, size, err := filter.Page.values()
	if err != nil {
		return nil, err
	}
	if len(filter.Sources) == 0 {
		filter.Sources = []int{1, 3, 5, 10}
	}
	if filter.Sort == 0 {
		filter.Sort = 6
	}
	sources := make([]string, 0, len(filter.Sources))
	for _, source := range filter.Sources {
		sources = append(sources, strconv.Itoa(source))
	}
	q := url.Values{
		"page": {strconv.Itoa(n)}, "size": {strconv.Itoa(size)},
		"sourceTypes": {strings.Join(sources, ",")}, "sortType": {strconv.Itoa(filter.Sort)},
		"goodsName": {filter.Keyword},
	}
	return read[*GoodsPage](ctx, s.c, request{base: mall, path: cbp + "/web/cmc/goods/list", query: q})
}

func (s ShowcaseService) Cart(ctx context.Context, keyword string, p Page) (*GoodsPage, error) {
	n, size, err := p.values()
	if err != nil {
		return nil, err
	}
	return read[*GoodsPage](ctx, s.c, request{base: mall, path: cbp + "/web/selectionCart/item/page",
		body: map[string]any{"page": n, "size": size, "goodsName": keyword, "selectionCarItemType": -1, "windowShelveStatus": -1, "requestFrom": -1}})
}

// GoodsResult contains per-product status. A successful HTTP call can have failed items.
type GoodsResult struct {
	Infos []struct {
		Code       int    `json:"resCode"`
		Message    string `json:"resMsg"`
		OuterID    string `json:"outerId"`
		SourceType int    `json:"sourceType"`
	} `json:"infos"`
}

func (r GoodsResult) Err() error {
	for _, row := range r.Infos {
		if row.Code != 0 {
			return &APIError{Path: "goods", Code: row.Code, Message: row.Message}
		}
	}
	return nil
}
func goodsBody(items []Goods, cart bool) (map[string]any, error) {
	if len(items) == 0 {
		return nil, invalid("empty goods")
	}
	rows := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if item.OuterID == "" || item.SourceType <= 0 {
			return nil, invalid("outerId/sourceType")
		}
		row := map[string]any{"outerId": item.OuterID, "sourceType": item.SourceType}
		if cart {
			if item.ItemID == "" {
				return nil, invalid("itemId")
			}
			row["itemId"] = item.ItemID
		}
		rows = append(rows, row)
	}
	body := map[string]any{"goods": rows}
	if cart {
		body["fromType"] = 24
	}
	return body, nil
}
func (s ShowcaseService) updateCart(ctx context.Context, action string, body any) (*GoodsResult, error) {
	r, err := read[*GoodsResult](ctx, s.c, request{base: mall, path: cbp + "/web/selectionCart/item/" + action, body: body, write: true})
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, ErrResponse
	}
	return r, r.Err()
}
func (s ShowcaseService) AddToCart(ctx context.Context, items ...Goods) (*GoodsResult, error) {
	body, err := goodsBody(items, true)
	if err != nil {
		return nil, err
	}
	return s.updateCart(ctx, "add", body)
}
func (s ShowcaseService) RemoveFromCart(ctx context.Context, itemIDs ...string) (*GoodsResult, error) {
	if len(itemIDs) == 0 {
		return nil, invalid("item IDs")
	}
	for _, id := range itemIDs {
		if strings.TrimSpace(id) == "" {
			return nil, invalid("item ID")
		}
	}
	return s.updateCart(ctx, "delete", map[string]any{"itemIds": itemIDs})
}

// Publish starts an asynchronous listing job. Poll PublishResult with the returned ID.
func (s ShowcaseService) Publish(ctx context.Context, items ...Goods) (string, error) {
	body, err := goodsBody(items, false)
	if err != nil {
		return "", err
	}
	result, err := read[Data](ctx, s.c, request{base: mall, path: cbp + "/web/cmc/goods/item/batch/add", body: body, write: true})
	if err != nil {
		return "", err
	}
	id := strings.Trim(string(result), `"`)
	if !validTask(id) {
		return "", ErrResponse
	}
	return id, nil
}
func validTask(id string) bool {
	return id != "" && id != "null" && strings.Trim(id, "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ_-") == ""
}
func (s ShowcaseService) PublishResult(ctx context.Context, id string) (*GoodsResult, error) {
	if !validTask(id) {
		return nil, invalid("task ID")
	}
	r, err := read[*GoodsResult](ctx, s.c, request{base: mall, path: cbp + "/web/cmc/goods/item/batch/add/result/" + id, body: struct{}{}})
	if err != nil || r == nil {
		return r, err
	}
	return r, r.Err()
}

func (s ShowcaseService) updateItems(ctx context.Context, op int, ids []int64) error {
	if len(ids) == 0 {
		return invalid("oneIdList")
	}
	for _, id := range ids {
		if id <= 0 {
			return invalid("oneId")
		}
	}
	body := map[string]any{"oneIdList": ids}
	action := "delete"
	if op > 0 {
		action = "top"
		body["opType"] = op
	}
	return s.c.call(ctx, request{base: mall, path: windowBase + "/items/" + action, body: body, write: true}, nil)
}
func (s ShowcaseService) SetPinned(ctx context.Context, pin bool, oneIDs ...int64) error {
	op := 2
	if pin {
		op = 1
	}
	return s.updateItems(ctx, op, oneIDs)
}
func (s ShowcaseService) Remove(ctx context.Context, oneIDs ...int64) error {
	return s.updateItems(ctx, 0, oneIDs)
}

type ShopInfo struct {
	ID         int64  `json:"shopId"`
	MerchantID int64  `json:"merchantId"`
	Name       string `json:"shopName"`
	URL        string `json:"shopUrl"`
	Avatar     string `json:"avatar"`
	Intro      string `json:"shopIntroduction"`
	Status     int    `json:"shopStatus"`
}
type MerchantAccount struct {
	UID       int64      `json:"uid"`
	Name      string     `json:"uname"`
	Merchants []ShopInfo `json:"merchants"`
}

func (s ShopService) Account(ctx context.Context) (*MerchantAccount, error) {
	return read[*MerchantAccount](ctx, s.c, request{base: merchant, path: "/mall-merchant-portal/user/info"})
}
func (s ShopService) Info(ctx context.Context) (*ShopInfo, error) {
	return read[*ShopInfo](ctx, s.c, request{base: merchant, path: "/mall-merchant-items/one/shop/query-shop-info", body: struct{}{}})
}
func (s ShopService) Registration(ctx context.Context) (Data, error) {
	return read[Data](ctx, s.c, request{base: merchant, path: "/mall-merchant-items/merchant/getRegisterStatus", body: struct{}{}})
}
func (s ShopService) Products(ctx context.Context, p Page, ids ...int64) (*ListPage, error) {
	n, size, err := p.values()
	if err != nil {
		return nil, err
	}
	b := map[string]any{"pageNum": n, "pageSize": size, "scene": 1, "recyclingStatus": 0, "saleTypeNotIn": []int{8, 11}, "useLatestVersionInfo": true}
	if len(ids) > 0 {
		keys := make([]string, 0, len(ids))
		for _, id := range ids {
			if id <= 0 {
				return nil, invalid("itemsId")
			}
			keys = append(keys, number(id))
		}
		b["itemsIdList"] = keys
	}
	return read[*ListPage](ctx, s.c, request{base: merchant, path: "/mall-merchant-items/items/list", body: b})
}
func (s ShopService) Orders(ctx context.Context, p Page, ids ...string) (*OrderPage, error) {
	n, size, err := p.values()
	if err != nil {
		return nil, err
	}
	body := map[string]any{"pageIndex": n, "pageSize": size, "querySource": 1}
	if len(ids) > 0 {
		body["orderIds"] = ids
	}
	return read[*OrderPage](ctx, s.c, request{base: merchant, path: "/mall-merchant-order/merchant/order/list", body: body})
}
func (s ShopService) Order(ctx context.Context, id string) (Data, error) {
	if strings.TrimSpace(id) == "" {
		return nil, invalid("orderId")
	}
	return read[Data](ctx, s.c, request{base: merchant, path: "/mall-merchant-order/merchant/order/detail/v2", query: url.Values{"orderId": {id}}})
}
func (s ShopService) Commissions(ctx context.Context, p Page) (*ListPage, error) {
	n, size, err := p.values()
	if err != nil {
		return nil, err
	}
	return read[*ListPage](ctx, s.c, request{base: merchant, path: "/mall-merchant-scm/settle/merchant/commSettle/page", body: map[string]int{"page": n, "pageSize": size}})
}
func (s ShopService) AfterSales(ctx context.Context, p Page) (*ListPage, error) {
	n, size, err := p.values()
	if err != nil {
		return nil, err
	}
	return read[*ListPage](ctx, s.c, request{base: merchant, path: "/mall-merchant-refund/merchant/afterSale/list/query", body: map[string]int{"pageNum": n, "pageSize": size}})
}
