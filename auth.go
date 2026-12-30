package upkit

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
	"time"
)

// NewFromEnv reads BILI_COOKIE and optionally BILI_SHOP_COOKIE.
// A nonempty filename supplies fallback values using one KEY=value per line.
// No shell evaluation, environment changes or variable expansion takes place.
func NewFromEnv(filename string, opts ...Option) (*Client, error) {
	cookie, shop := os.Getenv("BILI_COOKIE"), os.Getenv("BILI_SHOP_COOKIE")
	if filename != "" && cookie == "" {
		data, err := os.ReadFile(filename)
		if err != nil {
			return nil, err
		}
		for _, line := range strings.Split(strings.TrimPrefix(string(data), "\ufeff"), "\n") {
			key, value, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			value = strings.TrimSpace(value)
			if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
				value = value[1 : len(value)-1]
			}
			switch strings.TrimSpace(key) {
			case "BILI_COOKIE":
				cookie = value
			case "BILI_SHOP_COOKIE":
				if shop == "" {
					shop = value
				}
			}
		}
	}
	if cookie == "" {
		return nil, ErrLogin
	}
	if shop != "" {
		opts = append([]Option{WithShopCookie(shop)}, opts...)
	}
	return New(cookie, opts...)
}

const navPath = "/x/web-interface/nav"

type Account struct {
	MID      int64  `json:"mid"`
	Name     string `json:"uname"`
	LoggedIn bool   `json:"isLogin"`
}

func (c *Client) Me(ctx context.Context) (*Account, error) {
	a, err := read[Account](ctx, c, request{base: api, path: navPath})
	if err != nil {
		return nil, err
	}
	if !a.LoggedIn || a.MID == 0 {
		return nil, ErrLogin
	}
	return &a, nil
}

type wbiCache struct {
	mu    sync.Mutex
	key   string
	until time.Time
}

func (c *Client) mixin(ctx context.Context) (string, error) {
	k := &c.keys
	k.mu.Lock()
	defer k.mu.Unlock()
	if time.Now().Before(k.until) {
		return k.key, nil
	}
	var nav struct {
		Images struct {
			Image string `json:"img_url"`
			Sub   string `json:"sub_url"`
		} `json:"wbi_img"`
	}
	if err := c.call(ctx, request{base: api, path: navPath, public: true}, &nav); err != nil {
		return "", err
	}
	source := ""
	for _, raw := range []string{nav.Images.Image, nav.Images.Sub} {
		u, err := url.Parse(raw)
		if err != nil {
			return "", ErrResponse
		}
		name := strings.TrimSuffix(path.Base(u.Path), path.Ext(u.Path))
		if len(name) != 32 {
			return "", ErrResponse
		}
		source += name
	}
	// WBI uses the first 32 positions in the web client's permutation.
	indexes := [...]int{46, 47, 18, 2, 53, 8, 23, 32, 15, 50, 10, 31, 58, 3, 45, 35, 27, 43, 5, 49, 33, 9, 42, 19, 29, 28, 14, 39, 12, 38, 41, 13}
	key := make([]byte, len(indexes))
	for i, j := range indexes {
		key[i] = source[j]
	}
	k.key = string(key)
	k.until = time.Now().Add(6 * time.Hour)
	return k.key, nil
}
func (c *Client) sign(ctx context.Context, q url.Values) error {
	key, err := c.mixin(ctx)
	if err != nil {
		return err
	}
	signQuery(q, key, time.Now().Unix())
	return nil
}
func signQuery(q url.Values, key string, ts int64) {
	q.Del("w_rid")
	q.Set("wts", number(ts))
	for name, values := range q {
		for i, value := range values {
			values[i] = strings.Map(func(r rune) rune {
				if strings.ContainsRune("!'()*", r) {
					return -1
				}
				return r
			}, value)
		}
		q[name] = values
	}
	canonical := strings.ReplaceAll(q.Encode(), "+", "%20")
	hash := md5.Sum([]byte(canonical + key))
	q.Set("w_rid", hex.EncodeToString(hash[:]))
}
