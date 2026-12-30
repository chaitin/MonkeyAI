package worker

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/control"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/envquery"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/lifecycle"
)

func (e entry) retired() bool {
	return e.Acknowledged && e.Target.DesiredState == lifecycle.DesiredDeleted && e.Result != nil && e.Result.Phase == "deleted"
}

func (e entry) timeline() envquery.Times {
	t := e.Times
	if e.retired() {
		t.ConfirmedAt = e.DeletionConfirmedAt
	}
	return t
}

// 心跳确认、同状态巡检和重放不应改变生命周期时间。
func (e *entry) recordTimes(old entry, now time.Time) {
	e.Times = old.Times
	if old.Target.EnvironmentID == "" && e.Target.Generation == 1 && e.Target.DesiredState == lifecycle.DesiredRunning {
		e.CreatedAt = &now
	}
	if e.Target.DesiredState != old.Target.DesiredState {
		e.UpdatedAt = &now
	}
	previous := old.PreviousPhase
	if old.Result != nil {
		previous = old.Result.Phase
	}
	if e.Result == nil {
		e.PreviousPhase = previous
		return
	}
	e.PreviousPhase = ""
	if previous != e.Result.Phase {
		e.UpdatedAt = &now
		switch e.Result.Phase {
		case "running":
			e.LastStartedAt = &now
		case "stopped":
			e.StoppedAt = &now
		case "deleted":
			e.DeletedAt = &now
		}
	}
}

// 已收到删除回执的记录不再参与调度，原始命令仍在磁盘上供 GC 核验。
type tombstone struct {
	summary     Summary
	sandboxRoot bool
	digest      string
}

func targetDigest(s lifecycle.Spec) string {
	raw, _ := json.Marshal(s)
	return control.Digest(raw)
}

func (w *Worker) publish(e entry) {
	id := e.Target.EnvironmentID
	if _, ok := w.entries[id]; !ok {
		w.listed = nil
		w.scheduled = nil
	}
	if e.retired() {
		w.history[id] = tombstone{summary: summarize(e), sandboxRoot: e.Target.SandboxRoot, digest: targetDigest(e.Target)}
		delete(w.entries, id)
		delete(w.checked, id)
		w.scheduled = nil
		return
	}
	delete(w.history, id)
	w.entries[id] = e
}

func (t tombstone) replay(s *lifecycle.Spec, raw json.RawMessage) error {
	if s.Generation < t.summary.Generation {
		return nil
	}
	if s.Generation > t.summary.Generation && s.DesiredState != lifecycle.DesiredDeleted {
		return lifecycle.ErrDeleted
	}
	prev := lifecycle.Spec{EnvironmentID: t.summary.EnvironmentID, SandboxRoot: t.sandboxRoot}
	if err := resolveSandboxRoot(s, raw, prev); err != nil {
		return err
	}
	prior := *s
	prior.Generation = t.summary.Generation
	if targetDigest(prior) != t.digest {
		if s.Generation > t.summary.Generation {
			return lifecycle.ErrDeleted
		}
		return errors.New("后台修改了已删除环境的同代次规格")
	}
	return nil
}
