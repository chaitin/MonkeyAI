package model

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/billing"
)

const (
	KindASR           Kind     = "asr"
	ProtocolRealtime  Protocol = "asr_realtime_ws"
	ProtocolBatch     Protocol = "asr_batch_http"
	ProviderBaizhiyun Provider = "baizhiyun"
	ProviderDashScope Provider = "aliyun_dashscope"
	ProviderDeepSeek  Provider = "deepseek"
)

type ASRConfig struct {
	Language    string `json:"language"`
	MaxSeconds  int    `json:"max_duration_seconds"`
	Timeout     int    `json:"timeout_seconds,omitempty"`
	Speaker     bool   `json:"speaker_diarization"`
	Punctuation *bool  `json:"punctuation_enabled,omitempty"`
	ITN         *bool  `json:"itn_enabled,omitempty"`
}

type ASRPricing struct {
	PerMinute *billing.Amount `json:"audio_credits_per_minute"`
}

func (c *ASRConfig) UnmarshalJSON(b []byte) error {
	type fields ASRConfig
	if err := strictASR(b, (*fields)(c)); err != nil {
		return err
	}
	var supplied map[string]json.RawMessage
	if err := json.Unmarshal(b, &supplied); err != nil {
		return err
	}
	if supplied["timeout_seconds"] != nil && c.Timeout <= 0 {
		return errors.New("等待秒数应为 1–120")
	}
	return nil
}
func (p *ASRPricing) UnmarshalJSON(b []byte) error {
	type fields ASRPricing
	return strictASR(b, (*fields)(p))
}
func strictASR(b []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

type ASROptions struct {
	Workspace string `json:"workspace_id,omitempty"`
	Region    string `json:"region,omitempty"`
	Resource  string `json:"resource_id,omitempty"`
	Storage   string `json:"storage_profile_id,omitempty"`
}
type AgentASRConfig struct {
	Language   string `json:"language"`
	MaxSeconds int    `json:"max_duration_seconds"`
	Speaker    bool   `json:"speaker_diarization"`
	Stream     bool   `json:"supports_stream"`
}

var workspaceID = regexp.MustCompile(`^[a-z0-9-]{1,63}$`)

func validateASR(m *Model) error {
	p := m.ASRPricing
	if p == nil || p.PerMinute == nil || *p.PerMinute < 0 {
		return errors.New("语音配置或每分钟积分无效，时长应为 1–120 秒")
	}
	if m.AdvancedConfig != (AdvancedConfig{}) || m.ImageConfig != nil || m.ImagePricing != nil ||
		m.VideoConfig != nil || m.VideoPricing != nil || m.EmbeddingConfig != nil {
		return errors.New("语音模型不可混用其他模型配置")
	}
	return validateASRConnection(m)
}

func validateASRConnection(m *Model) error {
	c := m.ASRConfig
	if c == nil || c.MaxSeconds < 1 || c.MaxSeconds > billing.MaxASRSeconds || c.Speaker || c.Timeout < 0 || c.Timeout > 120 {
		return errors.New("语音配置无效，时长应为 1–120 秒")
	}
	var opts ASROptions
	if len(m.ProviderOptions) > 0 && (strictASR(m.ProviderOptions, &opts) != nil || bytes.Equal(m.ProviderOptions, []byte("null"))) {
		return errors.New("语音模型供应商参数无效")
	}
	var endpoint string
	switch m.Provider {
	case ProviderBaizhiyun:
		if m.Protocol == ProtocolRealtime && m.ModelID == "speech-to-text" && opts == (ASROptions{}) {
			endpoint = "wss://asrmodel.app.baizhi.cloud/openapi/v1/realtime"
		}
	case ProviderDeepSeek:
		if m.Protocol == ProtocolBatch && m.ModelID == "deepseek-asr" && opts == (ASROptions{}) {
			endpoint = "https://api.deepseek.com/v1/tools/asr"
		}
	case ProviderDashScope:
		if !workspaceID.MatchString(opts.Workspace) || (opts.Region != "cn-beijing" && opts.Region != "ap-southeast-1") || opts.Resource != "" {
			return errors.New("百炼业务空间或地域无效")
		}
		host := opts.Workspace + "." + opts.Region + ".maas.aliyuncs.com"
		if m.ModelID == "fun-asr" && m.Protocol == ProtocolBatch && opts.Storage == "default" {
			endpoint = "https://" + host + "/api/v1/services/audio/asr/transcription"
		}
		if m.ModelID == "paraformer-realtime-v2" && m.Protocol == ProtocolRealtime && opts.Storage == "" {
			endpoint = "wss://" + host + "/api-ws/v1/inference"
		}
	case ProviderVolcengine:
		if m.Protocol == ProtocolRealtime && m.ModelID == "bigmodel" && opts == (ASROptions{Resource: opts.Resource}) && slices.Contains([]string{"volc.seedasr.sauc.duration", "volc.seedasr.sauc.concurrent"}, opts.Resource) {
			endpoint = "wss://openspeech.bytedance.com/api/v3/sauc/bigmodel_async"
		}
	}
	if endpoint == "" {
		return errors.New("语音供应商、模型、协议和参数不匹配")
	}
	if m.BaseURL == "" {
		m.BaseURL = endpoint
	}
	u, err := url.Parse(m.BaseURL)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(m.BaseURL, "#") || !strings.HasPrefix(endpoint, u.Scheme+"://") {
		return errors.New("语音端点必须使用对应的 WSS 或 HTTPS 地址且不含凭据、查询或片段")
	}
	if c.Timeout == 0 {
		c.Timeout = 15
		if m.Protocol == ProtocolBatch {
			c.Timeout = 60
		}
	}
	if c.Language == "" {
		c.Language = "auto"
	}
	if !ASRLanguage(m.ModelID, m.BaseURL, c.Language) {
		return errors.New("语音模型不支持指定语言")
	}
	if (c.ITN != nil || c.Punctuation != nil) && m.ModelID != "bigmodel" && m.ModelID != "paraformer-realtime-v2" {
		return errors.New("当前语音模型不支持设置标点或逆文本规范化")
	}
	m.ASROptions = &opts
	m.ProviderOptions, err = json.Marshal(opts)
	return err
}

func ASRLanguage(id, endpoint, lang string) bool {
	if lang == "auto" {
		return true
	}
	if id == "deepseek-asr" || (id == "bigmodel" && !strings.HasSuffix(endpoint, "/bigmodel_nostream")) {
		return false
	}
	return slices.Contains([]string{"zh", "zh-CN", "en", "en-US"}, lang) || (id == "paraformer-realtime-v2" && slices.Contains([]string{"ja", "ko", "yue", "de", "fr", "ru"}, lang))
}
