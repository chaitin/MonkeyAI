package worker

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/control"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/lifecycle"
)

func TestDeletionConfirmationTime(t *testing.T) {
	s := target(t)
	s.DesiredState = lifecycle.DesiredDeleted
	root := directory(t)
	_, client := server(t, s)
	w, err := New(root, &fakeExecutor{})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	cfg := control.Config{HostID: "host-test"}
	if err := w.Tick(t.Context(), client, cfg); err != nil {
		t.Fatal(err)
	}
	wait(t, func() bool { w.mu.Lock(); defer w.mu.Unlock(); return w.entries[s.EnvironmentID].Result != nil })
	if at, err := DeletionConfirmedAt(root, s); err != nil || !at.IsZero() {
		t.Fatal("提前开始保留期", at, err)
	}
	before := time.Now()
	if err := w.Tick(t.Context(), client, cfg); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, s.EnvironmentID+".json")
	past := before.Add(-30 * 24 * time.Hour)
	if err := os.Chtimes(path, past, past); err != nil {
		t.Fatal(err)
	}
	if at, err := DeletionConfirmedAt(root, s); err != nil || at.Before(before) || at.After(time.Now()) {
		t.Fatal("未持久化删除确认时间", at, err)
	}
	s.Volumes[0].ID = "another-volume"
	if _, err := DeletionConfirmedAt(root, s); err == nil {
		t.Fatal("错误接受不同卷绑定")
	}
}

func TestLastObservationMatchesInstanceAndGeneration(t *testing.T) {
	dir := t.TempDir()
	s := target(t)
	result := &Observation{EnvironmentID: s.EnvironmentID, InstanceID: s.InstanceID, Generation: s.Generation, Phase: "running"}
	raw, err := json.Marshal(entry{Target: s, Result: result})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, s.EnvironmentID+".json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := LastObservation(dir, s); err != nil || got == nil {
		t.Fatal(got, err)
	}
	old := s
	old.InstanceID = "other"
	if got, err := LastObservation(dir, old); err != nil || got != nil {
		t.Fatal(got, err)
	}
	s.Generation++
	if got, err := LastObservation(dir, s); err != nil || got != nil {
		t.Fatal(got, err)
	}
}
