package kb

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

type Batch struct {
	Scope    Scope
	Document string
	Revision int32
	Attempt  Attempt
}
type Embed func(context.Context, string, string) ([]float64, error)
type Progress interface {
	CheckBatch(context.Context, Scope, string, int32, Attempt) error
	Pending(context.Context, Scope, string) ([]PendingPoint, error)
	RotatePoint(context.Context, Scope, PendingPoint, Attempt, string) error
	ConfirmPoints(context.Context, Scope, string, []string) error
	CompleteBatch(context.Context, Batch, bool) error
}
type Transaction func(context.Context, func(Progress) error) error

func (b Batch) locked(ctx context.Context, tx Transaction, fn func(Progress) error) error {
	return tx(ctx, func(p Progress) error {
		if err := p.CheckBatch(ctx, b.Scope, b.Document, b.Revision, b.Attempt); err != nil {
			return err
		}
		return fn(p)
	})
}

var ErrExternal = errors.New("外置向量索引不可用")

// 上游错误可能带有模型输入。保留错误链，但不将远端诊断写入任务和日志。
type publishError struct{ cause error }

func (e publishError) Error() string   { return ErrExternal.Error() }
func (e publishError) Unwrap() []error { return []error{ErrExternal, e.cause} }

// 每次事务只读取或确认一批，模型和远端请求不持有主库连接。
func (b Batch) Publish(ctx context.Context, tx Transaction, index ExternalIndex, embed Embed) error {
	for {
		var pending []PendingPoint
		err := b.locked(ctx, tx, func(p Progress) error {
			var err error
			pending, err = p.Pending(ctx, b.Scope, b.Document)
			if err != nil {
				return err
			}
			if len(pending) == 0 {
				return p.CompleteBatch(ctx, b, false)
			}
			return nil
		})
		if err != nil || len(pending) == 0 {
			return err
		}
		ready, failure := b.write(ctx, tx, index, embed, pending)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(failure, ErrStale) {
			return failure
		}
		err = b.locked(ctx, tx, func(p Progress) error {
			if err := p.ConfirmPoints(ctx, b.Scope, b.Document, ready); err != nil {
				return err
			}
			if failure != nil {
				return p.CompleteBatch(ctx, b, true)
			}
			return nil
		})
		if err != nil {
			return err
		}
		if failure != nil {
			return publishError{failure}
		}
	}
}
func (b Batch) write(ctx context.Context, tx Transaction, index ExternalIndex, embed Embed, rows []PendingPoint) ([]string, error) {
	var ready, old []string
	for _, p := range rows {
		if p.JobID != b.Attempt.ID || p.Attempt != b.Attempt.Attempts {
			old = append(old, p.ID)
		}
	}
	if err := index.Prepare(ctx, b.Scope); err != nil {
		return nil, err
	}
	if len(old) > 0 {
		found, err := index.Exists(ctx, b.Scope, old)
		if err != nil {
			return nil, err
		}
		// 旧请求可能迟到。只复用已查证的点；重写必须换 ID，并先持久化旧点的清理责任。
		err = b.locked(ctx, tx, func(q Progress) error {
			for i, p := range rows {
				if p.JobID == b.Attempt.ID && p.Attempt == b.Attempt.Attempts {
					continue
				}
				if p.matches(found[p.ID]) {
					ready = append(ready, p.ID)
					rows[i].ID = ""
					continue
				}
				next := uuid.NewString()
				if err := q.RotatePoint(ctx, b.Scope, p, b.Attempt, next); err != nil {
					return err
				}
				rows[i].ID = next
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	var failure error
	var points []Point
	var ids []string
	for _, p := range rows {
		if p.ID == "" {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if embed == nil {
			return ready, ErrExternal
		}
		v, err := embed(ctx, b.Scope.ModelID, p.Content)
		if err == nil {
			err = ValidateVector(v, b.Scope.Dimension)
		}
		if err != nil {
			if failure == nil {
				failure = err
			}
			continue
		}
		p.Vector = v
		points = append(points, p.Point)
		ids = append(ids, p.ID)
	}
	if len(points) == 0 {
		return ready, failure
	}
	if err := b.locked(ctx, tx, func(Progress) error { return nil }); err != nil {
		return nil, err
	}
	writeErr := index.Upsert(ctx, b.Scope, points)
	found, err := index.Exists(ctx, b.Scope, ids)
	if err != nil {
		return ready, errors.Join(writeErr, err)
	}
	for _, p := range points {
		if p.matches(found[p.ID]) {
			ready = append(ready, p.ID)
		} else {
			failure = errors.Join(failure, ErrExternal, writeErr)
		}
	}
	return ready, failure
}
func (p Point) matches(other Point) bool {
	return p.ID == other.ID && p.ChunkID == other.ChunkID && p.Version == other.Version && p.FileType == other.FileType
}

type Collector interface {
	Garbage(context.Context, string) ([]Garbage, error)
	ForgetPoint(context.Context, string) error
	History(context.Context, string) ([]Scope, error)
	Orphans(context.Context, Scope, []string) ([]string, error)
	Prune(context.Context) error
}
type CollectTx func(context.Context, func(Collector) error) error

func (c ExternalConfig) Collect(ctx context.Context, tx CollectTx, sweep bool) error {
	var garbage []Garbage
	var scopes []Scope
	if err := tx(ctx, func(q Collector) error {
		var err error
		garbage, err = q.Garbage(ctx, c.Namespace)
		if err != nil {
			return err
		}
		if sweep {
			scopes, err = q.History(ctx, c.Namespace)
		}
		return err
	}); err != nil {
		return err
	}
	groups := map[Scope][]string{}
	for _, g := range garbage {
		groups[g.Scope] = append(groups[g.Scope], g.ID)
	}
	var result error
	for s, ids := range groups {
		if err := c.Index.Delete(ctx, s, ids); err != nil {
			result = err
			continue
		}
		if err := tx(ctx, func(q Collector) error {
			for _, id := range ids {
				if err := q.ForgetPoint(ctx, id); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	for _, s := range scopes {
		offset := ""
		for {
			ids, next, err := c.Index.Scroll(ctx, s, offset, 128)
			if err != nil {
				result = err
				break
			}
			var stale []string
			if err := tx(ctx, func(q Collector) error { var err error; stale, err = q.Orphans(ctx, s, ids); return err }); err != nil {
				return err
			}
			if len(stale) > 0 {
				if err = c.Index.Delete(ctx, s, stale); err != nil {
					result = err
					break
				}
			}
			if next == "" {
				break
			}
			if next == offset {
				return ErrExternal
			}
			offset = next
		}
	}
	return errors.Join(result, tx(ctx, func(q Collector) error { return q.Prune(ctx) }))
}
func (c ExternalConfig) RunCleanup(ctx context.Context, tx CollectTx, report func(error)) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for i := 0; ; i++ {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := c.Collect(ctx, tx, i%60 == 0); err != nil && ctx.Err() == nil {
				report(err)
			}
		}
	}
}
