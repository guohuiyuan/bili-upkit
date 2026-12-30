// Command restock tops up only the virtual SKUs explicitly named in a CSV.
package main

import (
	"context"
	"encoding/csv"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"

	up "github.com/guohuiyuan/bili-upkit"
)

type pair struct{ item, sku int64 }

func readPairs(r io.Reader) ([]pair, error) {
	cr := csv.NewReader(r)
	header, err := cr.Read()
	if err != nil {
		return nil, err
	}
	keys := map[string]int{}
	for i, col := range header {
		col = strings.TrimSpace(strings.TrimPrefix(col, "\ufeff"))
		if col == "商品ID" || col == "SKU ID" {
			if _, ok := keys[col]; ok {
				return nil, fmt.Errorf("duplicate column %s", col)
			}
			keys[col] = i
		}
	}
	if len(keys) != 2 {
		return nil, errors.New("expected 商品ID and SKU ID columns")
	}
	var pairs []pair
	seen := map[int64]bool{}
	for {
		row, e := cr.Read()
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, e
		}
		item, e1 := strconv.ParseInt(strings.TrimSpace(row[keys["商品ID"]]), 10, 64)
		sku, e2 := strconv.ParseInt(strings.TrimSpace(row[keys["SKU ID"]]), 10, 64)
		if e1 != nil || e2 != nil || item <= 0 || sku <= 0 || seen[sku] {
			return nil, fmt.Errorf("invalid or duplicate ID in record %d", len(pairs)+2)
		}
		seen[sku] = true
		pairs = append(pairs, pair{item, sku})
	}
	if len(pairs) == 0 {
		return nil, errors.New("empty list")
	}
	return pairs, nil
}

type inventory interface {
	VirtualItem(context.Context, int64) (*up.VirtualItem, error)
	ReplenishVirtual(context.Context, int64, int64, int, int) (int, error)
}

func checkPair(ctx context.Context, shop inventory, p pair, minimum, target int, apply bool) error {
	if apply {
		delta, e := shop.ReplenishVirtual(ctx, p.item, p.sku, minimum, target)
		if errors.Is(e, up.ErrVirtualInactive) {
			fmt.Printf("item=%d sku=%d skipped=inactive\n", p.item, p.sku)
			return nil
		}
		if e != nil {
			return e
		}
		fmt.Printf("item=%d sku=%d added=%d\n", p.item, p.sku, delta)
		return nil
	}
	item, e := shop.VirtualItem(ctx, p.item)
	if e != nil {
		return e
	}
	for _, k := range item.SKUs {
		if k.ID == p.sku {
			fmt.Printf("dry-run item=%d sku=%d review=%d status=%d stock=%d below_minimum=%t\n", p.item, p.sku, item.Review, item.Status, k.Stock, k.Stock < minimum)
			return nil
		}
	}
	return errors.New("SKU not found")
}

func run(ctx context.Context) error {
	file := flag.String("csv", "", "UTF-8 CSV with 商品ID and SKU ID")
	env := flag.String("env", ".env", "Cookie file")
	apply := flag.Bool("apply", false, "apply stock changes (default read only)")
	minimum := flag.Int("min", 100, "replenish when stock is below this threshold")
	target := flag.Int("target", 9999, "desired stock after replenishment")
	every := flag.Duration("every", 0, "repeat interval, e.g. 6h (default once)")
	flag.Parse()
	if *minimum < 1 || *target < *minimum || *target > 99999999 || (*every != 0 && *every < time.Minute) || *file == "" {
		return errors.New("provide -csv, 1 <= min <= target <= 99999999 and interval 0 or >= 1m")
	}
	f, e := os.Open(*file)
	if e != nil {
		return e
	}
	pairs, e := readPairs(f)
	f.Close()
	if e != nil {
		return e
	}
	c, e := up.NewFromEnv(*env)
	if e != nil {
		return e
	}
	for {
		for i, p := range pairs {
			if i > 0 {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(350 * time.Millisecond):
				}
			}
			if err := checkPair(ctx, c.Shop(), p, *minimum, *target, *apply); err != nil {
				return fmt.Errorf("item %d sku %d: %w", p.item, p.sku, err)
			}
		}
		if *every == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(*every):
		}
	}
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if err := run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
