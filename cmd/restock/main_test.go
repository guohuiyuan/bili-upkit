package main

import (
	"context"
	"strings"
	"testing"

	up "github.com/guohuiyuan/bili-upkit"
)

func TestPairs(t *testing.T) {
	const header = "\ufeff科目,SKU ID,商品ID\n"
	got, e := readPairs(strings.NewReader(header + "示例,4000000000,22\n示例2,3000000000,23\n"))
	if e != nil || len(got) != 2 || got[0] != (pair{22, 4000000000}) {
		t.Fatal(got, e)
	}
	for _, raw := range []string{header, header + "x,1,2\ny,1,2\n", header + "x,1,2\ny,0,3\n", header + "x,1", "商品ID,商品ID,SKU ID\n1,1,2\n", "name,SKU ID\nx,1\n"} {
		if result, err := readPairs(strings.NewReader(raw)); err == nil || result != nil {
			t.Fatal(raw)
		}
	}
}

type stub struct{ read, write int }

func (s *stub) VirtualItem(ctx context.Context, id int64) (*up.VirtualItem, error) {
	s.read++
	return &up.VirtualItem{ItemID: id, SKUs: []up.VirtualSKU{{ID: 2, Stock: 0}}}, nil
}
func (s *stub) ReplenishVirtual(ctx context.Context, item, sku int64, min, target int) (int, error) {
	if item == 3 {
		return 0, up.ErrVirtualInactive
	}
	if item == 4 {
		return 0, up.ErrResponse
	}
	s.write++
	return target, nil
}
func TestDryRun(t *testing.T) {
	s := new(stub)
	if err := checkPair(context.Background(), s, pair{1, 2}, 10, 50, false); err != nil || s.read != 1 || s.write != 0 {
		t.Fatal(err)
	}
	if err := checkPair(context.Background(), s, pair{1, 2}, 10, 50, true); err != nil || s.write != 1 {
		t.Fatal(err)
	}
	if err := checkPair(context.Background(), s, pair{3, 2}, 10, 50, true); err != nil || s.write != 1 {
		t.Fatal(err)
	}
	if err := checkPair(context.Background(), s, pair{4, 2}, 10, 50, true); err != up.ErrResponse {
		t.Fatal(err)
	}
}
