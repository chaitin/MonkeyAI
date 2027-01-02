package host

import (
	"context"
	"path/filepath"

	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/control"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/preflight"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/vmhost"
)

func Report(ctx context.Context, cfg control.Config) (preflight.Report, error) {
	key, err := control.Key(control.KeyPath)
	if err != nil {
		return preflight.Report{}, err
	}
	client, err := cfg.Client(key)
	if err != nil {
		return preflight.Report{}, err
	}
	native, err := vmhost.New(filepath.Join(cfg.DataDir, "firecracker"), filepath.Join(root, "firecracker"), cfg, client)
	if err != nil {
		return preflight.Report{}, err
	}
	defer native.Close()
	return native.Report(ctx, cfg)
}
func (Executor) Report(ctx context.Context, cfg control.Config) (preflight.Report, error) {
	return Report(ctx, cfg)
}
