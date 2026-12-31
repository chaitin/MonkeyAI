package web

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"strings"
)

// WithRevision 只回传用于 If-Match 的已发布修订号，不按内容哈希协商 304。
func WithRevision() ResponseOption[map[string]any] {
	return func(opts *responseOptions[map[string]any]) {
		opts.write = func(w http.ResponseWriter, r *http.Request, value map[string]any) error {
			body, err := json.Marshal(value)
			if err != nil {
				return err
			}
			SetRevision(w, value["revision"], value["review_status"] != nil)
			writeJSON(r.Context(), w, http.StatusOK, append(body, '\n'))
			return nil
		}
	}
}

func SetRevision(w http.ResponseWriter, revision any, draft bool) {
	if revision != nil {
		w.Header().Set("ETag", fmt.Sprintf(`"%v"`, revision))
	}
	if revision == nil || draft {
		w.Header().Set("Cache-Control", "private, no-store")
		return
	}
	w.Header().Set("Cache-Control", "private, no-cache")
}

// WithETag 根据处理器返回的 JSON 对象生成 version 和 ETag，不跳过业务查询。
func WithETag() ResponseOption[map[string]any] {
	return func(opts *responseOptions[map[string]any]) {
		if opts.method != http.MethodGet {
			panic("条件缓存只适用于 GET")
		}
		opts.write = writeCached
	}
}

func writeCached(w http.ResponseWriter, r *http.Request, value map[string]any) error {
	data := make(map[string]any, len(value)+1)
	maps.Copy(data, value)
	delete(data, "version")
	body, err := json.Marshal(data)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(body)
	version := "sha256:" + hex.EncodeToString(digest[:])
	etag := `"` + version + `"`
	matched := matchesETag(r.Header, etag)
	if !matched {
		data["version"] = version
		body, err = json.Marshal(data)
		if err != nil {
			return err
		}
	}

	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, no-cache")
	if matched {
		w.WriteHeader(http.StatusNotModified)
		return nil
	}
	writeJSON(r.Context(), w, http.StatusOK, body)
	return nil
}

func matchesETag(header http.Header, etag string) bool {
	for _, line := range header.Values("If-None-Match") {
		for tag := range strings.SplitSeq(line, ",") {
			tag = strings.TrimSpace(tag)
			if tag == "*" || strings.TrimPrefix(tag, "W/") == etag {
				return true
			}
		}
	}
	return false
}
