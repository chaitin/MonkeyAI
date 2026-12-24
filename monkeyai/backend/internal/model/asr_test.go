package model

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/billing"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	"strings"
	"testing"
)

type asrRepo struct {
	*repositoryStub
	defaultID string
}

func (r asrRepo) DefaultASR(context.Context) (string, error) { return r.defaultID, nil }

func asrInput() SaveInput {
	return SaveInput{Kind: KindASR, ModelID: "speech-to-text", Provider: ProviderBaizhiyun, Protocol: ProtocolRealtime, DisplayName: "实时语音", APIKey: "fixture-key", Authorization: Authorization{AllUsers: true}, ASRConfig: &ASRConfig{MaxSeconds: 60}, ASRPricing: &ASRPricing{PerMinute: new(billing.Amount)}}
}
func TestASRModel(t *testing.T) {
	for _, tc := range []struct {
		provider Provider
		id       string
		protocol Protocol
		options  string
	}{
		{ProviderBaizhiyun, "speech-to-text", ProtocolRealtime, "{}"},
		{ProviderDashScope, "paraformer-realtime-v2", ProtocolRealtime, `{"workspace_id":"test","region":"cn-beijing"}`},
		{ProviderVolcengine, "bigmodel", ProtocolRealtime, `{"resource_id":"volc.seedasr.sauc.duration"}`},
		{ProviderDashScope, "fun-asr", ProtocolBatch, `{"workspace_id":"test","region":"cn-beijing","storage_profile_id":"default"}`},
		{ProviderDeepSeek, "deepseek-asr", ProtocolBatch, "{}"},
	} {
		in := asrInput()
		in.ModelID, in.Provider, in.Protocol, in.ProviderOptions = tc.id, tc.provider, tc.protocol, json.RawMessage(tc.options)
		svc := NewService(&repositoryStub{}).WithASR(t.TempDir(), true)
		m, err := svc.Create(t.Context(), "admin", in)
		if err != nil || m.BaseURL == "" || m.ASRConfig.Language != "auto" || m.ASRConfig.Timeout == 0 {
			t.Fatal(tc.id, err)
		}
		if tc.id == "fun-asr" {
			if _, err := NewService(&repositoryStub{}).Create(t.Context(), "admin", in); !errors.Is(err, errASRStorage) {
				t.Fatal(err)
			}
		}
	}
	for _, change := range []func(*SaveInput){
		func(i *SaveInput) { i.OwnershipType = "user" },
		func(i *SaveInput) { i.ASRConfig.MaxSeconds = 121 },
		func(i *SaveInput) { i.ASRPricing = nil },
		func(i *SaveInput) { *i.ASRPricing.PerMinute = -1 },
		func(i *SaveInput) { i.AdvancedConfig = validInput().AdvancedConfig },
		func(i *SaveInput) { i.ImageConfig = &ImageConfig{} },
		func(i *SaveInput) { i.Protocol = ProtocolBatch },
		func(i *SaveInput) { i.BaseURL = "https://invalid.example" },
		func(i *SaveInput) { i.ProviderOptions = json.RawMessage(`{"secret":true}`) },
	} {
		in := asrInput()
		change(&in)
		if _, err := systemModelFromInput(in); err == nil {
			t.Fatal("非法配置通过校验")
		}
	}
	if _, err := userModelFromInput(UserInput{Kind: KindASR}); err == nil {
		t.Fatal("不能自建语音模型")
	}
	text := validInput()
	text.ASRConfig = asrInput().ASRConfig
	if _, err := systemModelFromInput(text); err == nil {
		t.Fatal("文本模型不能配置语音参数")
	}
}
func TestASRCatalogAndResolve(t *testing.T) {
	repo := &asrRepo{repositoryStub: &repositoryStub{}, defaultID: "20222222-2222-4222-8222-222222222222"}
	s := NewService(repo)
	m, err := s.Create(t.Context(), "admin", asrInput())
	if err != nil {
		t.Fatal(err)
	}
	m.ID = repo.defaultID
	repo.models = append(repo.models, m, Model{Kind: KindText})
	data, err := s.asrCatalog(t.Context(), "u", resource.CatalogFilter{}, nil, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(data)
	if data["total_count"] != 2 || !strings.Contains(string(encoded), "speech-to-text@"+m.ID) || strings.Contains(string(encoded), "fixture-key") {
		t.Fatal("默认项、分页或凭据过滤错误")
	}
	if _, err := s.ResolveASR(t.Context(), "u", m.ModelID); !errors.Is(err, ErrAmbiguousASR) {
		t.Fatal(err)
	}
	if _, err := s.ResolveASR(t.Context(), "u", "wrong@"+m.ID); !errors.Is(err, ErrUnauthorized) {
		t.Fatal(err)
	}
	if t1, err := s.ResolveASR(t.Context(), "u", m.ModelID+"@"+m.ID); err != nil || t1.ID != m.ID {
		t.Fatal(err)
	}
	repo.models[1].Enabled = false
	data, err = s.asrCatalog(t.Context(), "u", resource.CatalogFilter{}, nil, 1, 1)
	encoded, _ = json.Marshal(data)
	if err != nil || !strings.Contains(string(encoded), `"default_asr_model":null`) {
		t.Fatal("停用后仍暴露默认项")
	}
}
func TestASRProbeTarget(t *testing.T) {
	repo := &repositoryStub{}
	s := NewService(repo)
	stored, err := s.Create(t.Context(), "admin", asrInput())
	if err != nil {
		t.Fatal(err)
	}
	in := ASRProbeInput{ModelResourceID: stored.ID, ModelID: stored.ModelID, Provider: stored.Provider,
		Protocol: stored.Protocol, BaseURL: stored.BaseURL, ASRConfig: asrInput().ASRConfig}
	target, err := s.ASRProbeTarget(t.Context(), in)
	if err != nil || target.APIKey != stored.APIKey {
		t.Fatal("编辑时未复用已保存凭据", err)
	}
	in.BaseURL = "wss://changed.example.test/asr"
	if _, err = s.ASRProbeTarget(t.Context(), in); err == nil {
		t.Fatal("不能向新地址发送已保存凭据")
	}
	in.APIKey = "new-fixture"
	target, err = s.ASRProbeTarget(t.Context(), in)
	if err != nil || target.APIKey != in.APIKey || target.BaseURL != in.BaseURL || len(repo.models) != 1 || repo.models[0].APIKey != stored.APIKey {
		t.Fatal("测试应只使用草稿而不保存模型", err)
	}
}

func TestASRLegacyKey(t *testing.T) {
	s := NewService(&repositoryStub{}).WithASR(t.TempDir(), false)
	in := asrInput()
	in.ModelID = "bigmodel"
	in.Provider = ProviderVolcengine
	in.APIKey = ""
	in.ProviderOptions = json.RawMessage(`{"resource_id":"volc.seedasr.sauc.duration","app_key":"app-fixture","access_key":"access-fixture"}`)
	m, err := s.Create(t.Context(), "admin", in)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(m.APIKey+string(m.ProviderOptions), "fixture") {
		t.Fatal("凭据未分离")
	}
	target, err := s.ResolveASR(t.Context(), "u", "bigmodel")
	if err != nil || target.AccessKey != "access-fixture" || target.AppKey != "app-fixture" {
		t.Fatal("旧版凭据无法读取", err)
	}
}
