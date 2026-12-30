package host

import (
	"context"
	"fmt"
	"slices"

	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/envquery"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/lifecycle"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/worker"
)

func (g *gcScan) candidates(ctx context.Context, opts GCOptions) ([]gcItem, error) {
	selected := make(map[string]bool, len(opts.IDs))
	for _, id := range opts.IDs {
		selected[id] = false
	}
	var rows []gcItem
	var pending []int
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
		times, received, err := worker.Timeline(g.commands, s)
		row.Times = times
		row.ConfirmedAt = nil
		switch {
		case state.Phase != lifecycle.PhaseDeleted:
			row.Reason = "环境未删除"
		case err != nil:
			row.Status, row.Reason = "failed", err.Error()
		case !received:
			row.Reason = "尚未收到删除报告回执"
		default:
			pending = append(pending, len(rows))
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
	// 只认当前宿主已落库的结果，旧 ACK、命令时间和文件修改时间均不授权删除。
	for batch := range slices.Chunk(pending, 128) {
		ids := make([]string, len(batch))
		for j, index := range batch {
			ids[j] = rows[index].EnvironmentID
		}
		proofs, err := g.verify(ctx, ids)
		if err != nil {
			if opts.Apply {
				return nil, fmt.Errorf("核对后台删除状态失败，未开始回收：%w", err)
			}
			for _, idx := range pending {
				rows[idx].eligible = false
				rows[idx].ConfirmedAt = nil
				rows[idx].Status = "failed"
				rows[idx].Reason = "无法核实后台删除状态：" + err.Error()
			}
			break
		}
		for _, idx := range batch {
			r := &rows[idx]
			proof := proofs[r.EnvironmentID]
			if !proof.Matches(r.instance, r.generation) {
				r.Reason = "后台尚未确认本实例、本代次删除"
				continue
			}
			at := proof.ConfirmedAt.UTC()
			r.ConfirmedAt = &at
			if !g.force && !at.Before(g.cutoff) {
				r.Reason = "未超过保留期"
				continue
			}
			r.eligible = true
		}
	}
	return rows, ctx.Err()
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
