package upkit

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const profile = "ugcfx/bup"

type uploadTicket struct {
	OK        int    `json:"OK"`
	Auth      string `json:"auth"`
	Endpoint  string `json:"endpoint"`
	URI       string `json:"upos_uri"`
	CID       int64  `json:"biz_id"`
	ChunkSize int64  `json:"chunk_size"`
}

// Only UPOS receives the temporary token. Never forward the account cookie.
func (t uploadTicket) target() (string, error) {
	raw := t.Endpoint
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "" {
		return "", ErrResponse
	}
	host := u.Hostname()
	if !strings.HasPrefix(host, "upos-") || (!strings.HasSuffix(host, ".bilivideo.com") && !strings.HasSuffix(host, ".bilibili.com")) {
		return "", ErrResponse
	}
	key, ok := strings.CutPrefix(t.URI, "upos://")
	if !ok || key == "" || strings.HasPrefix(key, "/") || strings.ContainsAny(key, "?#%\\") || strings.Contains(key, "..") {
		return "", ErrResponse
	}
	u.Path = "/" + key
	return u.String(), nil
}

func (s CreatorService) preupload(ctx context.Context, name string, size int64) (uploadTicket, error) {
	var ticket uploadTicket
	h, err := s.c.headers(member, "/preupload", true, false)
	if err != nil {
		return ticket, err
	}
	q := url.Values{"name": {name}, "r": {"upos"}, "profile": {profile}, "size": {number(size)}, "ssl": {"0"}, "version": {"2.14.0.0"}, "build": {"2140000"}, "webVersion": {"2.13.0"}}
	if id := s.c.account.buvid; id != "" {
		q.Set("buvid", id)
	}
	raw, _, err := s.c.send(ctx, "GET", member+"/preupload", q, nil, h)
	if err != nil {
		return ticket, err
	}
	if json.Unmarshal(raw, &ticket) != nil {
		return ticket, ErrResponse
	}
	if ticket.OK != 1 || ticket.Auth == "" || ticket.CID <= 0 || ticket.ChunkSize <= 0 || ticket.ChunkSize > 64<<20 {
		var e struct{ Code int }
		if json.Unmarshal(raw, &e) == nil && e.Code != 0 {
			return ticket, &APIError{Path: "/preupload", Code: e.Code}
		}
		return ticket, fmt.Errorf("%w: invalid preupload ticket", ErrResponse)
	}
	return ticket, nil
}

// Uploaded represents an uploaded video that has not yet been submitted.
type Uploaded struct {
	CID      int64
	Filename string
}

func (u Uploaded) Part(title string) SubmissionPart {
	return SubmissionPart{CID: u.CID, Filename: u.Filename, Title: title}
}

// UploadFile uploads one local video. progress runs after each successful chunk and may be nil.
func (s CreatorService) UploadFile(ctx context.Context, filename string, progress func(sent, total int64)) (*Uploaded, error) {
	f, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, invalid("regular file required")
	}
	return s.Upload(ctx, filepath.Base(filename), info.Size(), f, progress)
}

type chunkReceipt struct {
	Number int64  `json:"partNumber"`
	Tag    string `json:"eTag"`
}

// Upload streams exactly size bytes in bounded chunks. A failure never triggers submission.
func (s CreatorService) Upload(ctx context.Context, name string, size int64, src io.Reader, progress func(sent, total int64)) (*Uploaded, error) {
	if size <= 0 || src == nil || name == "" || strings.ContainsAny(name, "/\\\r\n") {
		return nil, invalid("upload")
	}
	t, err := s.preupload(ctx, name, size)
	if err != nil {
		return nil, err
	}
	target, err := t.target()
	if err != nil {
		return nil, err
	}
	headers := func(contentType string) http.Header {
		h := make(http.Header)
		h.Set("X-Upos-Auth", t.Auth)
		h.Set("Content-Type", contentType)
		h.Set("Origin", member)
		h.Set("Referer", member+"/")
		return h
	}
	start := url.Values{"uploads": {""}, "output": {"json"}, "profile": {profile}, "filesize": {number(size)}, "partsize": {number(t.ChunkSize)}, "biz_id": {number(t.CID)}}
	raw, _, err := s.c.send(ctx, "POST", target, start, nil, headers("application/octet-stream"))
	if err != nil {
		return nil, err
	}
	var meta struct {
		ID string `json:"upload_id"`
	}
	if json.Unmarshal(raw, &meta) != nil || meta.ID == "" {
		return nil, fmt.Errorf("%w: UPOS init", ErrResponse)
	}
	count := 1 + (size-1)/t.ChunkSize
	buf := make([]byte, min(size, t.ChunkSize))
	var parts []chunkReceipt
	for i, offset := int64(0), int64(0); offset < size; i++ {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		length := min(t.ChunkSize, size-offset)
		chunk := buf[:length]
		if _, err = io.ReadFull(src, chunk); err != nil {
			return nil, fmt.Errorf("read chunk %d: %w", i+1, err)
		}
		q := url.Values{
			"uploadId": {meta.ID}, "chunk": {number(i)}, "chunks": {number(count)},
			"partNumber": {number(i + 1)}, "start": {number(offset)}, "end": {number(offset + length)},
			"size": {number(length)}, "total": {number(size)},
		}
		payload, h, err := s.c.send(ctx, "PUT", target, q, chunk, headers("application/octet-stream"))
		if err != nil {
			return nil, fmt.Errorf("upload chunk %d: %w", i+1, err)
		}
		tag := strings.Trim(h.Get("ETag"), `"`)
		if tag == "" {
			if strings.TrimSpace(string(payload)) != "MULTIPART_PUT_SUCCESS" {
				return nil, fmt.Errorf("%w: UPOS chunk %d", ErrResponse, i+1)
			}
			hash := md5.Sum(chunk)
			tag = hex.EncodeToString(hash[:])
		}
		parts = append(parts, chunkReceipt{i + 1, tag})
		offset += length
		if progress != nil {
			progress(offset, size)
		}
	}
	finish := url.Values{"output": {"json"}, "name": {name}, "profile": {profile}, "uploadId": {meta.ID}, "biz_id": {number(t.CID)}}
	body, err := json.Marshal(map[string]any{"parts": parts})
	if err != nil {
		return nil, err
	}
	raw, _, err = s.c.send(ctx, "POST", target, finish, body, headers("application/json"))
	if err != nil {
		return nil, err
	}
	var final struct {
		OK  int
		Key string
	}
	if json.Unmarshal(raw, &final) != nil || final.OK != 1 || final.Key == "" {
		return nil, fmt.Errorf("%w: UPOS finish", ErrResponse)
	}
	filename := strings.TrimSuffix(path.Base(final.Key), path.Ext(final.Key))
	if filename == "" || filename == "." || filename == "/" {
		return nil, ErrResponse
	}
	return &Uploaded{CID: t.CID, Filename: filename}, nil
}
