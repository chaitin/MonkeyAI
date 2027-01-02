package worker

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/control"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/lifecycle"
)

type SwitchSnapshot struct {
	DrainProtocol int      `json:"drain_protocol"`
	ServerID      string   `json:"server_id"`
	Running       []string `json:"running"`
}

// SwitchReady 只读已落盘的命令和实例状态；切换前及停止 Engine 后各核对一次。
func SwitchReady(root string) (SwitchSnapshot, error) {
	snapshot := SwitchSnapshot{DrainProtocol: 1}
	dir := filepath.Join(root, "commands")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return snapshot, err
	}
	states := lifecycle.FileStore{Root: filepath.Join(root, "environments", "states")}
	checked := map[string]bool{}
	for _, item := range entries {
		if !strings.HasSuffix(item.Name(), ".json") {
			continue
		}
		job, err := readEntry(filepath.Join(dir, item.Name()))
		if err != nil {
			return snapshot, err
		}
		s := job.Target
		// 正常运行的实例会周期性上报，巡检结果尚未确认不代表正在变更。
		if job.Result == nil || job.Result.Phase != "running" && (!job.Acknowledged || job.Result.Phase != "stopped" && job.Result.Phase != "deleted") {
			return snapshot, fmt.Errorf("请等待云电脑操作结束并确认状态：%s", s.EnvironmentID)
		}
		if job.Result.Phase == "deleted" {
			continue
		}
		state, err := states.Load(s.EnvironmentID)
		if err != nil || string(state.Phase) != job.Result.Phase || state.Spec.DesiredState != s.DesiredState || state.Spec.Generation != s.Generation || state.Spec.InstanceID != s.InstanceID {
			return snapshot, fmt.Errorf("云电脑状态记录不一致：%s", s.EnvironmentID)
		}
		checked[item.Name()] = true
		if state.Phase == lifecycle.PhaseRunning {
			snapshot.Running = append(snapshot.Running, control.RouteKey(s.EnvironmentID, s.InstanceID, s.Generation))
		}
		if s.Runtime != nil {
			if snapshot.ServerID != "" && snapshot.ServerID != s.Runtime.ServerID {
				return snapshot, errors.New("宿主存在不同后台身份的云电脑")
			}
			snapshot.ServerID = s.Runtime.ServerID
		}
	}
	records, err := os.ReadDir(states.Root)
	if err != nil && !os.IsNotExist(err) {
		return snapshot, err
	}
	for _, record := range records {
		name := record.Name()
		if !strings.HasSuffix(name, ".json") || checked[name] {
			continue
		}
		state, err := states.Load(strings.TrimSuffix(name, ".json"))
		if err != nil || state.Phase != lifecycle.PhaseDeleted {
			return snapshot, fmt.Errorf("未能核对云电脑命令：%s", name)
		}
	}
	return snapshot, nil
}
