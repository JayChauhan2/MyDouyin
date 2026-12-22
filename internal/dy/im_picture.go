package dy

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/url"
	"strings"
)

// DMPicture keeps the message key separate from the CDN requests and cache keys.
type DMPicture struct {
	ID            string
	Video         bool
	thumb, origin []string
	key           string
	inline        []byte
	local         func() ([]byte, error)
}

type imResource struct {
	Thumb  []string `json:"thumb_url_list"`
	Medium []string `json:"medium_url_list"`
	Large  []string `json:"large_url_list"`
	Origin []string `json:"origin_url_list"`
	URLs   []string `json:"url_list"`
	Key    string   `json:"skey"`
}

func (r imResource) picture(content []byte, inline string, video bool, fallback ...[]string) *DMPicture {
	urls := func(lists ...[]string) []string {
		var out []string
		for _, list := range lists {
			for _, raw := range list {
				u, err := url.Parse(raw)
				if err == nil && u.Hostname() != "" && u.User == nil && (u.Scheme == "https" || u.Scheme == "http") {
					out = append(out, raw)
				}
			}
		}
		return out
	}
	p := &DMPicture{Video: video, key: r.Key, thumb: urls(r.Thumb, r.Medium), origin: urls(r.Origin, r.Large, r.URLs)}
	if len(p.thumb)+len(p.origin) == 0 {
		p.origin, p.key = urls(fallback...), ""
	}
	if strings.HasPrefix(inline, "data:image/") {
		_, inline, _ = strings.Cut(inline, ",")
	}
	if data, err := base64.StdEncoding.DecodeString(inline); err == nil {
		p.inline = data
	}
	if len(p.thumb)+len(p.origin)+len(p.inline) == 0 {
		return nil
	}
	p.ID = sha256Hex(content)
	return p
}

// Load prefers a small rendition in chat and the original for viewing or saving.
func (p *DMPicture) Load(fetch func(string) ([]byte, error), full bool) ([]byte, error) {
	if p.local != nil {
		return p.local()
	}
	first, second := p.thumb, p.origin
	if full {
		first, second = second, first
	} else if len(p.inline) > 0 {
		return p.inline, nil
	}
	var gcm cipher.AEAD
	if key, err := hex.DecodeString(p.key); err == nil && len(key) != 0 {
		if block, err := aes.NewCipher(key); err == nil {
			gcm, _ = cipher.NewGCM(block)
		}
	}
	for _, urls := range [][]string{first, second} {
		for _, u := range urls {
			data, err := fetch(u)
			if err != nil || len(data) == 0 {
				continue
			}
			if gcm == nil {
				return data, nil
			}
			// Each size carries its own nonce prefix and trailing authentication tag.
			n := gcm.NonceSize()
			if len(data) >= n+gcm.Overhead() {
				if plain, err := gcm.Open(nil, data[:n], data[n:], nil); err == nil {
					return plain, nil
				}
			}
		}
	}
	if len(p.inline) > 0 {
		return p.inline, nil
	}
	return nil, errors.New("图片没载入")
}

// dmVideoChunkSize matches Douyin IM cipher_v2 video chunking (im_upload.go).
const dmVideoChunkSize = 512 << 10

// DMVideo is a direct video attachment in a Douyin DM (kind 30) whose CDN URLs
// were carried by the message, optionally AES-GCM encrypted with skey.
type DMVideo struct {
	ID            string
	Width, Height int
	urls          []string
	key           string
}

type imVideo struct {
	URLs      []string `json:"url_list"`
	Origin    []string `json:"origin_url_list"`
	PlayURL   string   `json:"play_url"`
	MainURL   string   `json:"main_url"`
	BackupURL string   `json:"backup_url"`
	Key       string   `json:"skey"`
	TKey      string   `json:"tkey"`
}

func (v imVideo) video(content []byte, width, height int, fallback ...[]string) *DMVideo {
	seen := map[string]bool{}
	var urls []string
	add := func(list ...string) {
		for _, raw := range list {
			if raw == "" || seen[raw] {
				continue
			}
			u, err := url.Parse(raw)
			if err == nil && u.Hostname() != "" && u.User == nil && (u.Scheme == "https" || u.Scheme == "http") {
				seen[raw] = true
				urls = append(urls, raw)
			}
		}
	}
	add(v.PlayURL, v.MainURL, v.BackupURL)
	add(v.Origin...)
	add(v.URLs...)
	key := v.Key
	if len(urls) == 0 {
		for _, list := range fallback {
			add(list...)
		}
		if len(urls) > 0 {
			key = ""
		}
	}
	if len(urls) == 0 {
		return nil
	}
	return &DMVideo{
		ID:     sha256Hex(content),
		Width:  width,
		Height: height,
		urls:   urls,
		key:    key,
	}
}

// Encrypted reports whether the video CDN payload is encrypted with skey.
func (v *DMVideo) Encrypted() bool { return v != nil && v.key != "" }

// URLs returns a copy of the validated video CDN URLs.
func (v *DMVideo) URLs() []string {
	if v == nil || len(v.urls) == 0 {
		return nil
	}
	out := make([]string, len(v.urls))
	copy(out, v.urls)
	return out
}

// Load downloads and (when skey is present) decrypts the DM video bytes.
// Supports both single-blob AES-GCM and 512 KiB chunked cipher_v2 AES-GCM.
func (v *DMVideo) Load(fetch func(string) ([]byte, error)) ([]byte, error) {
	if v == nil || len(v.urls) == 0 {
		return nil, errors.New("私信视频地址不可用")
	}
	var gcm cipher.AEAD
	if v.key != "" {
		key, err := hex.DecodeString(v.key)
		if err != nil || len(key) == 0 {
			return nil, errors.New("私信视频密钥无效")
		}
		block, err := aes.NewCipher(key)
		if err != nil {
			return nil, errors.New("私信视频密钥无效")
		}
		gcm, err = cipher.NewGCM(block)
		if err != nil {
			return nil, errors.New("私信视频解密器初始化失败")
		}
	}
	for _, u := range v.urls {
		data, err := fetch(u)
		if err != nil || len(data) == 0 {
			continue
		}
		if gcm == nil {
			return data, nil
		}
		if plain, ok := decryptDMVideo(gcm, data); ok {
			return plain, nil
		}
	}
	return nil, errors.New("私信视频无法加载或解密")
}

func decryptDMVideo(gcm cipher.AEAD, data []byte) ([]byte, bool) {
	n, ov := gcm.NonceSize(), gcm.Overhead()
	if len(data) < n+ov {
		return nil, false
	}
	// Single-blob AES-GCM (same format as DMPicture).
	if plain, err := gcm.Open(nil, data[:n], data[n:], nil); err == nil {
		return plain, true
	}
	// Chunked AES-GCM (cipher_v2, aes_chunk_size = 524288).
	chunkEnc := n + dmVideoChunkSize + ov
	var out []byte
	for off := 0; off < len(data); {
		end := min(off+chunkEnc, len(data))
		chunk := data[off:end]
		if len(chunk) < n+ov {
			return nil, false
		}
		plain, err := gcm.Open(nil, chunk[:n], chunk[n:], nil)
		if err != nil {
			return nil, false
		}
		out = append(out, plain...)
		off = end
	}
	return out, len(out) > 0
}

// ParseDMVideoMessage parses a single kind-30 (or kind-8/27) IM message JSON
// into a Message, exported for core tests and callers constructing DM fixtures.
func DecodeDMChatForTest(kind uint64, content string) (Chat, error) {
	return chat(pb(nil).bytes(2, pb(nil).uint(6, kind).str(8, content)), "me")
}
