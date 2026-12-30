package upkit

import (
	"context"
	"encoding/json"
	"fmt"
)

// VirtualItem is the merchant's view of the current product. Approval,
// listing, available inventory and effective attachments are separate checks.
type VirtualItem struct {
	ItemID      int64        `json:"itemsId"`
	Title       string       `json:"name"`
	Status      int          `json:"status"`
	Review      int          `json:"isCheck"`
	SaleType    int          `json:"saleType"`
	SubSaleType int          `json:"subSaleType"`
	SKUs        []VirtualSKU `json:"skuList"`
}

type VirtualSKU struct {
	ID        int64            `json:"skuId"`
	PriceYuan json.Number      `json:"price"`
	Stock     int              `json:"stock"`
	Sales     int              `json:"sales"`
	Files     []DeliveryStatus `json:"attachmentList"`
}

// A missing stock field must never be interpreted as a sold-out SKU.
func (sku *VirtualSKU) UnmarshalJSON(data []byte) error {
	type plain VirtualSKU
	var in struct {
		plain
		Stock *int `json:"stock"`
	}
	if err := json.Unmarshal(data, &in); err != nil {
		return err
	}
	if in.Stock == nil || *in.Stock < 0 || in.ID <= 0 {
		return ErrResponse
	}
	*sku = VirtualSKU(in.plain)
	sku.Stock = *in.Stock
	return nil
}

// DeliveryStatus omits the private storage ID and download URL.
type DeliveryStatus struct {
	Name           string      `json:"fileName"`
	Bytes          json.Number `json:"rawFileSize"`
	Effective      bool        `json:"effective"`
	DownloadStatus int         `json:"downloadStatus"`
}

func (s ShopService) VirtualItem(ctx context.Context, itemID int64) (*VirtualItem, error) {
	if itemID <= 0 {
		return nil, invalid("item ID")
	}
	const op = "items/info"
	task, err := s.startMerchantTask(ctx, op, map[string]any{"itemsId": itemID, "draftId": nil}, false)
	if err != nil {
		return nil, err
	}
	data, err := s.waitMerchantTask(ctx, op, *task)
	if err != nil {
		return nil, err
	}
	var item VirtualItem
	if json.Unmarshal(data, &item) != nil || item.ItemID != itemID {
		return nil, ErrResponse
	}
	if item.SaleType != 10 || item.SubSaleType != 102 {
		return nil, invalid("expected an attachment-based virtual item")
	}
	return &item, nil
}

// AdjustStock applies a signed delta once. A timeout leaves the outcome
// unknown. Read back the SKU before considering another adjustment.
func (s ShopService) AdjustStock(ctx context.Context, itemID, skuID int64, delta int) error {
	if itemID <= 0 || skuID <= 0 || delta == 0 || delta < -99999999 || delta > 99999999 {
		return invalid("item ID, SKU ID or stock delta")
	}
	const op = "itemsSku/batchUpdateItemsSku"
	body := map[string]any{"updateItemsSkuList": []map[string]any{{"itemsId": itemID, "skuId": skuID, "zpEntityStockOffset": delta}}}
	task, err := s.startMerchantTask(ctx, op, body, true)
	if err != nil {
		return err
	}
	data, err := s.waitMerchantTask(ctx, op, *task)
	if err != nil {
		return err
	}
	var failed []Data
	if json.Unmarshal(data, &failed) != nil {
		return ErrResponse
	}
	if len(failed) > 0 {
		return fmt.Errorf("upkit: stock adjustment rejected for SKU %d", skuID)
	}
	return nil
}

// ErrVirtualInactive marks items still under review or no longer listed.
var ErrVirtualInactive = invalid("virtual item is not approved and listed")

// ReplenishVirtual checks one approved, listed SKU and tops it up to target
// when stock is below minimum. Returns the accepted increment, zero for a
// no-op. Run a single scheduler per SKU: the merchant API has no atomic
// compare-and-set. On error, reconcile stock before another call.
func (s ShopService) ReplenishVirtual(ctx context.Context, itemID, skuID int64, minimum, target int) (int, error) {
	if skuID <= 0 || minimum < 1 || target < minimum || target > 99999999 {
		return 0, invalid("SKU ID or stock thresholds")
	}
	item, err := s.VirtualItem(ctx, itemID)
	if err != nil {
		return 0, err
	}
	if item.Review != 3 || item.Status != 1 {
		return 0, ErrVirtualInactive
	}
	for _, sku := range item.SKUs {
		if sku.ID != skuID {
			continue
		}
		if sku.Stock >= minimum {
			return 0, nil
		}
		if len(sku.Files) == 0 {
			return 0, invalid("no delivery files")
		}
		for _, f := range sku.Files {
			if !f.Effective || f.DownloadStatus != 1 {
				return 0, invalid("delivery file unavailable")
			}
		}
		delta := target - sku.Stock
		if err := s.AdjustStock(ctx, itemID, skuID, delta); err != nil {
			return 0, err
		}
		return delta, nil
	}
	return 0, invalid("SKU does not belong to item")
}
