package upkit

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	blink   = "/xlive/app-blink/v1/"
	preLive = blink + "preLive/"
)

var ErrNoLiveRoom = errors.New("upkit: account has no live room")

type LiveRoom struct {
	RoomID         int64  `json:"room_id"`
	ShortID        int64  `json:"short_id"`
	UID            int64  `json:"uid"`
	Title          string `json:"title"`
	Description    string `json:"description"`
	Cover          string `json:"user_cover"`
	Status         int    `json:"live_status"` // 0 offline, 1 live, 2 looping
	LiveTime       string `json:"live_time"`
	Online         int64  `json:"online"`
	Followers      int64  `json:"attention"`
	AreaID         int64  `json:"area_id"`
	AreaName       string `json:"area_name"`
	ParentAreaID   int64  `json:"parent_area_id"`
	ParentAreaName string `json:"parent_area_name"`
	Tags           string `json:"tags"`
}

func (s LiveService) Room(ctx context.Context, roomID int64) (*LiveRoom, error) {
	if roomID <= 0 {
		return nil, invalid("room ID")
	}
	r, err := read[*LiveRoom](ctx, s.c, request{base: liveAPI, path: "/room/v1/Room/get_info", public: true, query: url.Values{"room_id": {number(roomID)}}})
	if err != nil {
		return nil, err
	}
	if r == nil || r.UID <= 0 || r.RoomID <= 0 {
		return nil, ErrResponse
	}
	return r, nil
}

func (s LiveService) RoomByUID(ctx context.Context, uid int64) (*LiveRoom, error) {
	if uid <= 0 {
		return nil, invalid("anchor UID")
	}
	var ref struct {
		RoomID int64 `json:"roomid"`
		Status *int  `json:"roomStatus"`
	}
	err := s.c.call(ctx, request{base: liveAPI, path: "/room/v1/Room/getRoomInfoOld", public: true, query: url.Values{"mid": {number(uid)}}}, &ref)
	if err != nil {
		return nil, err
	}
	if ref.Status != nil && *ref.Status == 0 {
		return nil, ErrNoLiveRoom
	}
	if ref.RoomID <= 0 {
		return nil, ErrResponse
	}
	room, err := s.Room(ctx, ref.RoomID)
	if err != nil {
		return nil, err
	}
	if room.UID != uid {
		return nil, ErrResponse
	}
	return room, nil
}

func (s LiveService) MyRoom(ctx context.Context) (*LiveRoom, error) {
	me, err := s.c.Me(ctx)
	if err != nil {
		return nil, err
	}
	return s.RoomByUID(ctx, me.MID)
}

type LiveCover struct {
	URL         string `json:"url"`
	AuditStatus int    `json:"auditStatus"`
	AuditReason string `json:"auditReason"`
}

type LiveTitleAudit struct {
	Title  string `json:"audit_title"`
	Status int    `json:"audit_title_status"`
	Reason string `json:"audit_title_reason"`
}

type LiveSettings struct {
	Title         string         `json:"title"`
	Audit         LiveTitleAudit `json:"audit_info"`
	Cover         LiveCover      `json:"cover"`
	VerticalCover LiveCover      `json:"coverVertical"`
	Intercept     struct {
		Required bool   `json:"need_intercept"`
		Message  string `json:"intercept_toast"`
	} `json:"cover_title_start_live_intercept"`
}

// PreLive reads the current account's draft and moderation state. Room
// returns what viewers see, which may differ while changes are reviewed.
func (s LiveService) PreLive(ctx context.Context) (*LiveSettings, error) {
	out, err := read[*LiveSettings](ctx, s.c, request{base: liveAPI, path: preLive + "PreLive", query: url.Values{"platform": {"web"}, "mobi_app": {"web"}, "build": {"1"}}})
	if err == nil && out == nil {
		return nil, ErrResponse
	}
	return out, err
}

type LiveAreaGroup struct {
	ID    int64      `json:"id"`
	Name  string     `json:"name"`
	Areas []LiveArea `json:"list"`
}
type LiveArea struct {
	ID       int64  `json:"id,string"`
	ParentID int64  `json:"parent_id,string"`
	Name     string `json:"name"`
	Pinyin   string `json:"pinyin"`
}

func (s LiveService) Areas(ctx context.Context) ([]LiveAreaGroup, error) {
	var out struct {
		Groups []LiveAreaGroup `json:"area_v1_info"`
	}
	err := s.c.call(ctx, request{base: liveAPI, path: preLive + "GetAreaListForLive", query: url.Values{"show_pinyin": {"1"}, "platform": {"pc"}}}, &out)
	return out.Groups, err
}

type LiveAnnouncement struct {
	RoomID  int64  `json:"room_id"`
	UID     int64  `json:"uid"`
	Content string `json:"content"`
	Status  int    `json:"status"`
	Created string `json:"ctime"`
}

func (s LiveService) Announcement(ctx context.Context, roomID, uid int64) (*LiveAnnouncement, error) {
	if roomID <= 0 || uid <= 0 {
		return nil, invalid("room ID or UID")
	}
	return read[*LiveAnnouncement](ctx, s.c, request{base: liveAPI, path: blink + "index/getRoomNews", query: url.Values{"room_id": {number(roomID)}, "uid": {number(uid)}}})
}

type LiveTag struct {
	ID      json.Number `json:"tag_id"`
	Content string      `json:"tag_content"`
}

func (s LiveService) Tags(ctx context.Context) ([]LiveTag, error) {
	var out struct {
		Tags []LiveTag `json:"tags"`
	}
	err := s.c.call(ctx, request{base: liveAPI, path: blink + "liveTagService/GetLiveTags"}, &out)
	return out.Tags, err
}

func (s LiveService) post(ctx context.Context, path string, form url.Values, out any) error {
	form.Set("csrf", s.c.account.csrf)
	form.Set("csrf_token", s.c.account.csrf)
	return s.c.call(ctx, request{base: liveAPI, path: path, body: form, write: true}, out)
}

func validLiveLine(value string, limit int) bool {
	return utf8.ValidString(value) && strings.TrimSpace(value) != "" && strings.IndexFunc(value, unicode.IsControl) < 0 && len(utf16.Encode([]rune(value))) <= limit
}

// ValidateLiveTitle checks the input length in UTF-16 units, as in Live Center.
func ValidateLiveTitle(title string) error {
	if !validLiveLine(title, 30) {
		return invalid("expected a nonblank single-line title up to 30 UTF-16 units")
	}
	return nil
}

// SetTitle submits only the title for review. It does not start a broadcast.
func (s LiveService) SetTitle(ctx context.Context, roomID int64, title string) error {
	if roomID <= 0 {
		return invalid("room ID")
	}
	if err := ValidateLiveTitle(title); err != nil {
		return err
	}
	return s.post(ctx, preLive+"UpdatePreLiveInfo", url.Values{"room_id": {number(roomID)}, "title": {title}, "platform": {"pc"}, "mobi_app": {"pc"}, "build": {"1"}}, nil)
}

// SetDescription replaces the room introduction. Empty text clears it.
func (s LiveService) SetDescription(ctx context.Context, roomID int64, description string) error {
	if roomID <= 0 || !utf8.ValidString(description) || strings.ContainsRune(description, 0) {
		return invalid("room ID or description")
	}
	return s.post(ctx, "/room/v1/Room/update", url.Values{"room_id": {number(roomID)}, "description": {description}}, nil)
}

// SetAnnouncement replaces the room announcement. Empty text clears it.
func (s LiveService) SetAnnouncement(ctx context.Context, roomID, uid int64, content string) error {
	if roomID <= 0 || uid <= 0 || !utf8.ValidString(content) || strings.ContainsRune(content, 0) {
		return invalid("room ID, UID or announcement")
	}
	// Live Center counts ASCII letters, digits and spaces as half a character.
	units := 0
	for _, r := range content {
		if r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || unicode.IsSpace(r) {
			units++
		} else {
			units += 2 * utf16.RuneLen(r)
		}
	}
	if units > 120 {
		return invalid("announcement exceeds 60 characters")
	}
	return s.post(ctx, blink+"index/updateRoomNews", url.Values{"room_id": {number(roomID)}, "uid": {number(uid)}, "content": {content}}, nil)
}

func (s LiveService) AddTag(ctx context.Context, tag string) error {
	if !validLiveLine(tag, 20) || strings.Contains(tag, ",") {
		return invalid("live tag")
	}
	return s.post(ctx, blink+"liveTagService/AddLiveTag", url.Values{"tag_content": {tag}}, nil)
}

func (s LiveService) RemoveTag(ctx context.Context, id int64) error {
	if id <= 0 {
		return invalid("live tag ID")
	}
	return s.post(ctx, blink+"liveTagService/DeleteLiveTag", url.Values{"tag_id": {number(id)}}, nil)
}

// ChangeArea changes the subarea of a running broadcast.
func (s LiveService) ChangeArea(ctx context.Context, roomID, areaID int64) error {
	if roomID <= 0 || areaID <= 0 {
		return invalid("room ID or subarea ID")
	}
	return s.post(ctx, "/xlive/app-blink/v2/room/AnchorChangeRoomArea", url.Values{"room_id": {number(roomID)}, "area_id": {number(areaID)}, "platform": {"pc"}}, nil)
}
