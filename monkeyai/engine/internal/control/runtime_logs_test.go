package control

import (
	"encoding/json"
	"testing"
)

func TestRuntimeContainerLogs(t *testing.T) {
	for _, tc := range []struct {
		config        string
		first, second bool
	}{
		{`{}`, true, true},
		{`{"runtime_container_logs":false}`, false, false},
		{`{"raw_log_environments":["env1"]}`, true, false},
		{`{"raw_log_environments":[]}`, false, false},
		{`{"runtime_container_logs":true,"raw_log_environments":["env1"]}`, true, true},
		{`{"runtime_container_logs":false,"raw_log_environments":["env1"]}`, false, false},
	} {
		var cfg Config
		if err := json.Unmarshal([]byte(tc.config), &cfg); err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		var saved Config
		if err := json.Unmarshal(raw, &saved); err != nil {
			t.Fatal(err)
		}
		if saved.RuntimeLogConfig.EnabledFor("env1") != tc.first || saved.RuntimeLogConfig.EnabledFor("env10") != tc.second {
			t.Errorf("日志策略不符合预期: %s", tc.config)
		}
	}
}
