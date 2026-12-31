// Package upkit implements Bilibili's web workflows for video creators.
// Each Client represents one account. It can be shared by concurrent callers.
package upkit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	api         = "https://api.bilibili.com"
	member      = "https://member.bilibili.com"
	liveAPI     = "https://api.live.bilibili.com"
	liveCenter  = "https://link.bilibili.com"
	mall        = "https://mall.bilibili.com"
	merchant    = "https://shop.bilibili.com"
	www         = "https://www.bilibili.com"
	maxResponse = 32 << 20
)

var (
	ErrLogin    = errors.New("upkit: login required or expired")
	ErrCSRF     = errors.New("upkit: missing or invalid bili_jct")
	ErrInvalid  = errors.New("upkit: invalid parameter")
	ErrResponse = errors.New("upkit: unexpected response")
)

// APIError preserves the platform code without storing the request or response body.
type APIError struct {
	Path    string
	Code    int
	Message string
}

func (e *APIError) Error() string { return fmt.Sprintf("upkit: %s (%d) %s", e.Path, e.Code, e.Message) }
func (e *APIError) Unwrap() error {
	switch e.Code {
	case -101, 80402021, 81211100, 83001002, 83000005:
		return ErrLogin
	case -111:
		return ErrCSRF
	}
	return nil
}

type HTTPError struct {
	Path       string
	StatusCode int
}

func (e *HTTPError) Error() string { return fmt.Sprintf("upkit: %s HTTP %d", e.Path, e.StatusCode) }

// Data retains the complete data object or array for endpoints with variable schemas.
type Data = json.RawMessage

type session struct{ raw, sess, csrf, buvid string }

func parseSession(raw string) (session, error) {
	if strings.ContainsAny(raw, "\r\n") {
		return session{}, fmt.Errorf("%w: multiline cookie", ErrInvalid)
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return session{}, nil
	}
	cookies, err := http.ParseCookie(raw)
	if err != nil {
		return session{}, fmt.Errorf("%w: Cookie header", ErrInvalid)
	}
	s := session{raw: raw}
	for _, cookie := range cookies {
		switch cookie.Name {
		case "SESSDATA":
			s.sess = cookie.Value
		case "bili_jct":
			s.csrf = cookie.Value
		case "buvid3":
			s.buvid = cookie.Value
		}
	}
	if s.sess == "" {
		return session{}, ErrLogin
	}
	return s, nil
}

type Client struct {
	http          http.Client
	account, shop session
	keys          wbiCache
}

// Keep credentials out of ordinary log formatting, including %#v.
func (*Client) String() string     { return "upkit.Client{redacted}" }
func (c *Client) GoString() string { return c.String() }

type Option func(*Client) error

// WithTransport allows proxies, instrumentation and tests. The transport sees credentials.
func WithTransport(t http.RoundTripper) Option {
	return func(c *Client) error {
		if t == nil {
			return ErrInvalid
		}
		c.http.Transport = t
		return nil
	}
}
func WithTimeout(d time.Duration) Option {
	return func(c *Client) error {
		if d < 0 {
			return ErrInvalid
		}
		c.http.Timeout = d
		return nil
	}
}

// WithShopCookie overrides the full Cookie header only for shop.bilibili.com.
func WithShopCookie(raw string) Option {
	return func(c *Client) error {
		s, err := parseSession(raw)
		if err != nil {
			return err
		}
		c.shop = s
		return nil
	}
}

// New accepts the Cookie request header value. Use "" for public video queries.
func New(cookie string, opts ...Option) (*Client, error) {
	s, err := parseSession(cookie)
	if err != nil {
		return nil, err
	}
	c := &Client{account: s, shop: s, http: http.Client{Timeout: 60 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	for _, opt := range opts {
		if opt == nil {
			return nil, ErrInvalid
		}
		if err = opt(c); err != nil {
			return nil, err
		}
	}
	return c, nil
}

type VideoService struct{ c *Client }
type LiveService struct{ c *Client }
type CreatorService struct{ c *Client }
type ShowcaseService struct{ c *Client }
type ShopService struct{ c *Client }

func (c *Client) Video() VideoService       { return VideoService{c} }
func (c *Client) Live() LiveService         { return LiveService{c} }
func (c *Client) Creator() CreatorService   { return CreatorService{c} }
func (c *Client) Showcase() ShowcaseService { return ShowcaseService{c} }
func (c *Client) Shop() ShopService         { return ShopService{c} }

// Page uses one-based numbering. A zero value requests page 1 with 20 entries.
type Page struct{ Number, Size int }

func (p Page) values() (int, int, error) {
	if p.Number < 0 || p.Size < 0 {
		return 0, 0, fmt.Errorf("%w: page", ErrInvalid)
	}
	if p.Number == 0 {
		p.Number = 1
	}
	if p.Size == 0 {
		p.Size = 20
	}
	return p.Number, p.Size, nil
}
func (p Page) query() (url.Values, error) {
	n, size, err := p.values()
	return url.Values{"pn": {strconv.Itoa(n)}, "ps": {strconv.Itoa(size)}}, err
}

type request struct {
	base, path            string
	query                 url.Values
	body                  any // url.Values for forms, otherwise JSON
	public, signed, write bool
}
type envelope struct {
	Code    *int   `json:"code"`
	Success *bool  `json:"success"`
	Status  string `json:"status"`
	Message string `json:"message"`
	Msg     string `json:"msg"`
	Data    Data   `json:"data"`
	Result  Data   `json:"result"`
}

func (c *Client) send(ctx context.Context, method, target string, q url.Values, body []byte, h http.Header) ([]byte, http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return nil, nil, ErrInvalid
	}
	req.Header = h
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/141.0.0.0 Safari/537.36")
	req.URL.RawQuery = q.Encode()
	resp, err := c.http.Do(req)
	if err != nil {
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err
		}
		return nil, nil, fmt.Errorf("upkit: %s: %w", req.URL.Path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, nil, &HTTPError{req.URL.Path, resp.StatusCode}
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return nil, nil, err
	}
	if len(raw) > maxResponse {
		return nil, nil, fmt.Errorf("%w: response too large", ErrResponse)
	}
	return raw, resp.Header, nil
}

func (c *Client) headers(base, path string, write, public bool) (http.Header, error) {
	s, origin := c.account, www
	switch base {
	case merchant:
		s, origin = c.shop, merchant
	case member:
		origin = member
	case liveAPI:
		origin = liveCenter
	case mall:
		origin = "https://cm.bilibili.com"
	case api:
	default:
		return nil, ErrInvalid
	}
	if !public && s.sess == "" {
		return nil, ErrLogin
	}
	if write && s.csrf == "" {
		return nil, ErrCSRF
	}
	h := make(http.Header)
	if strings.HasPrefix(path, "/community-hub/") {
		origin = merchant
		h.Set("sourceKey", "mall-up")
		h.Set("scene", "decorate")
	}
	h.Set("Origin", origin)
	h.Set("Referer", origin+"/")
	if base == liveAPI {
		h.Set("Referer", liveCenter+"/p/center/index")
	}
	if base == api && path == "/x/upload/web/image" {
		h.Set("Origin", "https://live.bilibili.com")
		h.Set("Referer", "https://live.bilibili.com/")
	}
	if s.raw != "" {
		h.Set("Cookie", s.raw)
	}
	return h, nil
}

func (c *Client) call(ctx context.Context, r request, out any) error {
	h, err := c.headers(r.base, r.path, r.write, r.public)
	if err != nil {
		return err
	}
	if r.signed {
		if err = c.sign(ctx, r.query); err != nil {
			return err
		}
	}
	var b []byte
	method := http.MethodGet
	if r.body != nil {
		method = http.MethodPost
		if form, ok := r.body.(url.Values); ok {
			h.Set("Content-Type", "application/x-www-form-urlencoded")
			b = []byte(form.Encode())
		} else {
			h.Set("Content-Type", "application/json")
			if b, err = json.Marshal(r.body); err != nil {
				return err
			}
		}
	}
	raw, _, err := c.send(ctx, method, r.base+r.path, r.query, b, h)
	if err != nil {
		return err
	}
	return c.decode(r, raw, out)
}

func (c *Client) decode(r request, raw []byte, out any) error {
	var env envelope
	if json.Unmarshal(raw, &env) != nil || (env.Code == nil && env.Success == nil && env.Status == "") {
		return fmt.Errorf("%w: %s", ErrResponse, r.path)
	}
	code := 0
	if env.Code != nil {
		code = *env.Code
	}
	// The guest navigation response still contains the public WBI image names.
	guest := r.path == navPath && code == -101 && r.public
	if !guest && (code != 0 || env.Success != nil && !*env.Success || env.Code == nil && env.Status != "" && env.Status != "success") {
		msg := env.Message
		if msg == "" {
			msg = env.Msg
		}
		for _, secret := range []string{c.account.sess, c.account.csrf, c.shop.sess, c.shop.csrf} {
			if secret != "" {
				msg = strings.ReplaceAll(msg, secret, "[redacted]")
			}
		}
		return &APIError{r.path, code, msg}
	}
	if out == nil {
		return nil
	}
	data := env.Data
	if len(data) == 0 || env.Status == "success" && string(data) == "null" && len(env.Result) > 0 {
		data = env.Result
	}
	if len(data) == 0 {
		return fmt.Errorf("%w: %s missing data", ErrResponse, r.path)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%w: %s: %w", ErrResponse, r.path, err)
	}
	return nil
}

func read[T any](ctx context.Context, c *Client, r request) (T, error) {
	var result T
	err := c.call(ctx, r, &result)
	return result, err
}
func number(n int64) string     { return strconv.FormatInt(n, 10) }
func invalid(name string) error { return fmt.Errorf("%w: %s", ErrInvalid, name) }
