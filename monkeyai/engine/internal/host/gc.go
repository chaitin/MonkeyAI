package host

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/control"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/dockerapi"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/driver"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/envquery"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/lifecycle"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/storage"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/vmdisk"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/worker"
)

type GCOptions struct {
	envquery.Options
	NoSize    bool
	Workers   int
	IDs       []string // nil 表示全部已删除环境，显式空列表不能扩大范围。
	OlderThan time.Duration
	Apply     bool
	Force     bool
}

type GCReport struct {
	Total            int        `json:"total"`
	DryRun           bool       `json:"dry_run"`
	Force            bool       `json:"force,omitempty"`
	DiskUsageBytes   *int64     `json:"disk_usage_bytes,omitempty"`
	Cutoff           time.Time  `json:"cutoff"`
	Environments     []GCResult `json:"environments"`
	ReclaimableBytes *int64     `json:"reclaimable_bytes,omitempty"`
}

type GCResult struct {
	envquery.Times
	EnvironmentID    string          `json:"environment_id"`
	Driver           string          `json:"driver"`
	Phase            lifecycle.Phase `json:"phase"`
	DiskUsageBytes   *int64          `json:"disk_usage_bytes,omitempty"`
	Status           string          `json:"status"`
	Reason           string          `json:"reason,omitempty"`
	ReclaimableBytes *int64          `json:"reclaimable_bytes,omitempty"`
}

func GC(ctx context.Context, opts GCOptions) (GCReport, error) {
	if runtime.GOOS != "linux" || os.Geteuid() != 0 {
		return GCReport{}, errors.New("环境回收需要 Linux root")
	}
	var disks diskInventory
	return collectEnvironments(ctx, root, opts, gcOps{collect: disks.collect, usage: disks.usage})
}

func (i *diskInventory) collect(ctx context.Context, s lifecycle.Spec, apply bool) ([]string, error) {
	if s.Driver == "gvisor" {
		// 用只读索引快速跳过已清空的历史记录；有数据时实际删除必须走驱动实时校验。
		paths, err := i.paths(s)
		if err != nil || len(paths) == 0 {
			return paths, err
		}
		if !apply {
			return paths, i.checkContainers(ctx, s, paths)
		}
	}
	d, err := open(s.Driver)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	return d.Collect(ctx, s, apply)
}

func (i *diskInventory) checkContainers(ctx context.Context, s lifecycle.Spec, paths []string) error {
	i.once.Do(func() {
		client := dockerapi.New(dockerapi.Socket)
		defer client.Close()
		i.refs, i.refErr = driver.ReadReferences(ctx, client)
	})
	if i.refErr != nil {
		return i.refErr
	}
	return i.refs.Check(filepath.Join(root, "instances"), s, storage.ReferencePaths(s, paths))
}

type diskInventory struct {
	mu      sync.Mutex
	once    sync.Once
	refs    *driver.References
	refErr  error
	data    string
	volumes *storage.VolumeIndex
	mounts  storage.Mounts
}

func (i *diskInventory) prepare(driver string) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.mounts == nil {
		mounts, err := storage.ReadMounts()
		if err != nil {
			return err
		}
		i.mounts = mounts
	}
	if i.data == "" {
		cfg, err := loadConfig()
		if err != nil {
			return err
		}
		if !filepath.IsAbs(cfg.DataDir) || filepath.Clean(cfg.DataDir) != cfg.DataDir || cfg.DataDir == "/" {
			return errors.New("宿主数据目录无效")
		}
		i.data = cfg.DataDir
	}
	if driver == "gvisor" && i.volumes == nil {
		m, err := storage.New(i.data)
		if err != nil {
			return err
		}
		i.volumes, err = m.VolumeIndex()
		return err
	}
	return nil
}

// 只读盘点不打开运行中的执行驱动，也不持有运行环境的操作锁。
func (i *diskInventory) paths(s lifecycle.Spec) ([]string, error) {
	if err := i.prepare(s.Driver); err != nil {
		return nil, err
	}
	switch s.Driver {
	case "gvisor":
		paths, err := i.volumes.Paths(s)
		if err != nil {
			return nil, err
		}
		return paths, i.mounts.Check(storage.ReferencePaths(s, paths))
	case "firecracker":
		dir, err := vmdisk.UsageDir(filepath.Join(i.data, "firecracker", "disks"), s.EnvironmentID, s.InstanceID, s.VirtualMachine.DiskBytes)
		if err != nil {
			return nil, err
		}
		return []string{dir}, i.mounts.Check([]string{dir})
	default:
		return nil, errors.New("未知环境驱动")
	}
}

func (i *diskInventory) usage(ctx context.Context, s lifecycle.Spec) (int64, error) {
	paths, err := i.paths(s)
	if err != nil {
		return 0, err
	}
	if len(paths) == 0 {
		return 0, errors.New("没有可核实的持久卷登记")
	}
	usage, err := storage.Measure(ctx, paths)
	return usage.Used, err
}

// 驱动返回已核对的回收目录。正式清理不复用预跑快照。
type collectFunc func(context.Context, lifecycle.Spec, bool) ([]string, error)

type gcOps struct {
	collect collectFunc
	usage   func(context.Context, lifecycle.Spec) (int64, error)
}

func (opts GCOptions) Validate() error {
	if err := opts.Options.Validate(true); err != nil {
		return err
	}
	if opts.Workers < 0 || opts.Workers > 8 {
		return errors.New("--workers 必须为 1 至 8")
	}
	if opts.Apply && (opts.Status != "" || opts.Offset != 0) {
		return errors.New("--status 和 --offset 仅用于预跑")
	}
	if opts.NoSize && opts.BySize() {
		return errors.New("--no-size 不能与按大小排序同时使用")
	}
	if opts.OlderThan <= 0 {
		return errors.New("回收必须指定正保留期")
	}
	if opts.Force && len(opts.IDs) == 0 {
		return errors.New("强制回收必须指定环境 ID")
	}
	if opts.IDs != nil && len(opts.IDs) == 0 {
		return errors.New("指定的环境列表不能为空")
	}
	for _, id := range opts.IDs {
		if !lifecycle.ValidEnvironmentID(id) {
			return errors.New("环境 ID 无效")
		}
	}
	return nil
}

type gcItem struct {
	GCResult
	instance   string
	generation int64
	eligible   bool
	paths      []string
}

func (r gcItem) key() envquery.Key {
	return envquery.Key{ID: r.EnvironmentID, Driver: r.Driver, Status: string(r.Phase), Times: r.Times, Size: r.DiskUsageBytes, Reclaimable: r.ReclaimableBytes}
}

type gcScan struct {
	gcOps
	store    lifecycle.FileStore
	commands string
	cutoff   time.Time
	force    bool
	pinned   map[string]bool
}

func (g *gcScan) candidates(ctx context.Context, opts GCOptions) ([]gcItem, error) {
	selected := make(map[string]bool, len(opts.IDs))
	for _, id := range opts.IDs {
		selected[id] = false
	}
	var rows []gcItem
	// 先校验整批选择，并保护所有未删除环境（包括已停止环境）的卷。
	err := g.store.Walk(ctx, func(state lifecycle.State) error {
		s := state.Spec
		id := s.EnvironmentID
		_, requested := selected[id]
		if requested && opts.Apply && state.Phase != lifecycle.PhaseDeleted {
			return fmt.Errorf("环境 %s 状态为 %s，未删除，拒绝整批回收", id, state.Phase)
		}
		if s.Driver == "gvisor" && state.Phase != lifecycle.PhaseDeleted {
			for _, v := range s.Volumes {
				g.pinned[v.ID] = true
			}
		}
		if requested {
			selected[id] = true
		}
		if opts.IDs != nil && !requested || opts.Status != "" && opts.Status != string(state.Phase) {
			return nil
		}
		row := gcItem{GCResult: GCResult{EnvironmentID: id, Driver: s.Driver, Phase: state.Phase, Status: "skipped"}, instance: s.InstanceID, generation: s.Generation}
		times, err := worker.Timeline(g.commands, s)
		row.Times = times
		switch {
		case state.Phase != lifecycle.PhaseDeleted:
			row.Reason = "环境未删除"
		case err != nil:
			row.Status, row.Reason = "failed", err.Error()
		case times.ConfirmedAt == nil || times.ConfirmedAt.IsZero():
			row.Reason = "后台尚未确认删除"
		case !g.force && !times.ConfirmedAt.Before(g.cutoff):
			row.Reason = "未超过保留期"
		default:
			row.eligible = true
		}
		rows = append(rows, row)
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, id := range opts.IDs {
		if !selected[id] {
			return nil, fmt.Errorf("未找到指定环境：%s", id)
		}
	}
	return rows, nil
}

func collectEnvironments(ctx context.Context, dir string, opts GCOptions, ops gcOps) (GCReport, error) {
	if err := opts.Validate(); err != nil {
		return GCReport{}, err
	}
	if opts.Workers == 0 {
		opts.Workers = 2
	}
	if opts.Order == "" {
		opts.Order = "confirmed_at"
	}
	g := gcScan{gcOps: ops, store: lifecycle.FileStore{Root: filepath.Join(dir, "states")}, commands: filepath.Join(filepath.Dir(dir), "commands"), cutoff: time.Now().UTC().Add(-opts.OlderThan), force: opts.Force, pinned: map[string]bool{}}
	rows, err := g.candidates(ctx, opts)
	if err != nil {
		return GCReport{}, err
	}
	report := GCReport{Total: len(rows), DryRun: !opts.Apply, Force: opts.Force, Cutoff: g.cutoff, Environments: []GCResult{}}
	// 有限额时先只读核对，确定同一批目标。正式删除失败不从页外递补。
	preflight := !opts.Apply || opts.Limit != 0 || opts.BySize()
	if opts.Limit > 0 && !opts.BySize() {
		rows, err = g.metadataPage(ctx, rows, opts.Options)
		if err != nil {
			return GCReport{}, err
		}
	} else {
		if preflight {
			err = scanGC(ctx, rows, opts.Workers, func(r *gcItem) {
				if r.eligible {
					g.check(ctx, r, false)
				}
				if opts.BySize() && (!opts.Apply || r.Status == "planned") {
					g.measure(ctx, r)
				}
			})
			if err != nil {
				return GCReport{}, err
			}
		}
		slices.SortFunc(rows, func(a, b gcItem) int {
			if (a.Status == "planned") != (b.Status == "planned") {
				if a.Status == "planned" {
					return -1
				}
				return 1
			}
			return opts.Compare(a.key(), b.key())
		})
		rows = envquery.Page(rows, opts.Options)
	}
	if report.DryRun && !opts.NoSize {
		report.DiskUsageBytes = new(int64)
		report.ReclaimableBytes = new(int64)
		if !opts.BySize() {
			if err := scanGC(ctx, rows, opts.Workers, func(r *gcItem) { g.measure(ctx, r) }); err != nil {
				return GCReport{}, err
			}
		}
	}
	failed := 0
	for j := range rows {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		row := &rows[j]
		if opts.Apply {
			row.DiskUsageBytes, row.ReclaimableBytes = nil, nil
			if row.Status == "planned" || !preflight && row.eligible {
				g.check(ctx, row, true)
			}
		}
		if row.Status == "failed" {
			failed++
		}
		if row.DiskUsageBytes != nil {
			if *row.DiskUsageBytes > math.MaxInt64-*report.DiskUsageBytes {
				return report, errors.New("磁盘占用总量溢出")
			}
			*report.DiskUsageBytes += *row.DiskUsageBytes
			if row.ReclaimableBytes != nil {
				*report.ReclaimableBytes += *row.ReclaimableBytes
			}
		}
		report.Environments = append(report.Environments, row.GCResult)
	}
	if failed > 0 {
		return report, fmt.Errorf("%d 个环境回收检查或清理失败", failed)
	}
	return report, ctx.Err()
}

// 元数据已足够排序时，按顺序核对到本页末尾。非回收项只在待回收项不足时补齐页面。
func (g *gcScan) metadataPage(ctx context.Context, rows []gcItem, q envquery.Options) ([]gcItem, error) {
	if q.Offset >= len(rows) {
		return nil, nil
	}
	slices.SortFunc(rows, func(a, b gcItem) int { return q.Compare(a.key(), b.key()) })
	end := q.Offset + min(q.Limit, len(rows)-q.Offset)
	var planned, other []gcItem
	for j := range rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		r := &rows[j]
		if r.eligible {
			g.check(ctx, r, false)
		}
		if r.Status == "planned" {
			planned = append(planned, *r)
			if len(planned) == end {
				break
			}
		} else if len(other) < end {
			other = append(other, *r)
		}
	}
	return envquery.Page(append(planned, other...), q), nil
}

func scanGC(ctx context.Context, rows []gcItem, workers int, visit func(*gcItem)) error {
	jobs := make(chan *gcItem)
	var wg sync.WaitGroup
	for range min(workers, len(rows)) {
		wg.Go(func() {
			for row := range jobs {
				if ctx.Err() != nil {
					return
				}
				visit(row)
			}
		})
	}
send:
	for j := range rows {
		select {
		case jobs <- &rows[j]:
		case <-ctx.Done():
			break send
		}
	}
	close(jobs)
	wg.Wait()
	return ctx.Err()
}

func (g *gcScan) measure(ctx context.Context, r *gcItem) {
	if len(r.paths) > 0 {
		usage, err := storage.Measure(ctx, r.paths)
		if err != nil {
			r.Status, r.Reason = "failed", err.Error()
			return
		}
		r.DiskUsageBytes = &usage.Used
		if r.Status == "planned" {
			r.ReclaimableBytes = &usage.Reclaimable
		}
		return
	}
	if r.eligible && r.Status == "skipped" {
		r.DiskUsageBytes = new(int64)
		return
	}
	state, err := g.store.Load(r.EnvironmentID)
	if err == nil && (state.Spec.InstanceID != r.instance || state.Spec.Generation != r.generation || state.Phase != r.Phase) {
		err = errors.New("环境状态已变化")
	}
	if err == nil {
		var used int64
		used, err = g.usage(ctx, state.Spec)
		if err == nil {
			r.DiskUsageBytes = &used
			return
		}
	}
	r.Reason += "；占用未统计：" + err.Error()
}

func (g *gcScan) check(ctx context.Context, r *gcItem, apply bool) {
	if err := g.collectLocked(ctx, r, apply); err != nil {
		r.Status, r.Reason = "failed", err.Error()
	}
}

func (g *gcScan) collectLocked(ctx context.Context, r *gcItem, apply bool) error {
	dir := filepath.Dir(g.store.Root)
	// 与 apply、inspect 和手动销毁共用环境锁；列表快照不能作为删除依据。
	unlock, err := control.Lock(filepath.Join(dir, "locks", storage.Key(r.EnvironmentID)+".lock"))
	if err != nil {
		return err
	}
	defer unlock()
	state, err := g.store.Load(r.EnvironmentID)
	if err != nil {
		return err
	}
	s := state.Spec
	r.Phase = state.Phase
	if state.Phase != lifecycle.PhaseDeleted || state.ProviderRef != "" || s.Driver != r.Driver || s.DesiredState != lifecycle.DesiredDeleted || s.Generation != r.generation || s.InstanceID != r.instance {
		return errors.New("环境尚未完成删除或状态发生变化")
	}
	at, err := worker.DeletionConfirmedAt(g.commands, s)
	if err != nil {
		return err
	}
	if at.IsZero() || r.ConfirmedAt == nil || !at.Equal(*r.ConfirmedAt) {
		return errors.New("后台删除确认已变化")
	}
	if !g.force && !at.Before(g.cutoff) {
		return errors.New("未超过保留期")
	}
	if s.Driver == "gvisor" {
		for _, v := range s.Volumes {
			if g.pinned[v.ID] {
				return fmt.Errorf("持久卷 %s 仍被未删除环境引用", v.ID)
			}
		}
	}
	paths, err := g.collect(ctx, s, apply)
	if err != nil {
		return err
	}
	r.paths = paths
	switch {
	case len(paths) == 0:
		r.Status, r.Reason = "skipped", "没有待回收数据"
	case apply:
		r.Status = "collected"
	default:
		r.Status = "planned"
	}
	return nil
}
