package control

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// 首项是唯一允许拉取的入口，其余仅用于识别 Docker 已有的本地镜像。
func (c *Client) RegistryReferences(reference string) []string {
	host, repository, ok := strings.Cut(reference, "/")
	if c == nil || !ok || !strings.HasPrefix(repository, "environments/") {
		return []string{reference}
	}
	for _, known := range c.registryHosts {
		if !strings.EqualFold(known, host) {
			continue
		}
		refs := make([]string, len(c.registryHosts))
		for i, domain := range c.registryHosts {
			refs[i] = domain + "/" + repository
		}
		return refs
	}
	return []string{reference}
}

func (c *Client) RegistryAuth(host, reference string) (string, error) {
	server, err := url.Parse(c.URL)
	if err != nil || host == "" {
		return "", errors.New("宿主仓库身份无效")
	}
	registry, repository, ok := strings.Cut(reference, "/")
	if !ok || !strings.EqualFold(registry, server.Host) || !strings.HasPrefix(repository, "environments/") {
		return "", errors.New("环境镜像必须从当前 server 仓库获取")
	}
	expires := time.Now().Add(30 * time.Minute).Unix()
	message := []byte("monkeyai-engine/registry/v1\n" + c.Server + "\n" + host + "\n" + strconv.FormatInt(expires, 10))
	token, err := json.Marshal(struct {
		ExpiresAt int64  `json:"expires_at"`
		Signature []byte `json:"signature"`
	}{expires, ed25519.Sign(c.Key, message)})
	if err != nil {
		return "", err
	}
	auth, err := json.Marshal(map[string]string{"username": host, "password": base64.RawURLEncoding.EncodeToString(token), "serveraddress": server.Host})
	if err != nil {
		return "", err
	}
	return base64.URLEncoding.EncodeToString(auth), nil
}
