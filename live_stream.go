package upkit

import (
	"context"
	"encoding/json"
	"net/url"
)

// LiveTransition intentionally omits push URLs and keys. Check Status and
// Warning even after a successful request: the service may require verification.
type LiveTransition struct {
	Status  string          `json:"status"`
	TryTime json.RawMessage `json:"try_time"`
	Warning struct {
		Toast string `json:"toast"`
	} `json:"third_party_stream_warning"`
}

func (s LiveService) transition(ctx context.Context, path string, form url.Values, signed bool) (*LiveTransition, error) {
	var result LiveTransition
	var err error
	if signed {
		// Live Center signs the query on this POST, leaving the form body empty.
		form.Set("csrf", s.c.account.csrf)
		form.Set("csrf_token", s.c.account.csrf)
		err = s.c.call(ctx, request{base: liveAPI, path: path, query: form, body: url.Values{}, write: true, signed: true}, &result)
	} else {
		err = s.post(ctx, path, form, &result)
	}
	if err != nil {
		return nil, err
	}
	if result.Status == "" {
		return nil, ErrResponse
	}
	return &result, nil
}

// Start requests a real broadcast in the given subarea. It does not push media.
func (s LiveService) Start(ctx context.Context, roomID, areaID int64) (*LiveTransition, error) {
	if roomID <= 0 || areaID <= 0 {
		return nil, invalid("room ID or subarea ID")
	}
	return s.transition(ctx, blink+"streaming/WebLiveCenterStartLive", url.Values{
		"room_id": {number(roomID)}, "area_v2": {number(areaID)}, "platform": {"pc"}, "backup_stream": {"0"},
	}, true)
}

// Stop requests the end of a real broadcast.
func (s LiveService) Stop(ctx context.Context, roomID int64) (*LiveTransition, error) {
	if roomID <= 0 {
		return nil, invalid("room ID")
	}
	return s.transition(ctx, "/room/v1/Room/stopLive", url.Values{"room_id": {number(roomID)}, "platform": {"pc"}}, false)
}

// LiveStream holds credentials for an encoder. Keep individual fields private.
type LiveStream struct {
	Address string `json:"-"`
	Key     string `json:"-"`
}

func (LiveStream) String() string     { return "upkit.LiveStream{redacted}" }
func (v LiveStream) GoString() string { return v.String() }

// Stream obtains the current account's RTMP address and key without resetting it.
// Neither MyRoom nor PreLive calls this endpoint.
func (s LiveService) Stream(ctx context.Context) (*LiveStream, error) {
	var result struct {
		RTMP struct {
			Address string `json:"addr"`
			Key     string `json:"code"`
		} `json:"addr"`
	}
	if err := s.post(ctx, blink+"live/FetchWebUpStreamAddr", url.Values{"platform": {"pc"}, "backup_stream": {"0"}}, &result); err != nil {
		return nil, err
	}
	if result.RTMP.Address == "" || result.RTMP.Key == "" {
		return nil, ErrResponse
	}
	return &LiveStream{Address: result.RTMP.Address, Key: result.RTMP.Key}, nil
}
