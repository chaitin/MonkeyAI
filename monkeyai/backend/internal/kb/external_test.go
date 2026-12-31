package kb

import (
	"context"
	"errors"
	"testing"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/model"
	pgkb "github.com/chaitin/MonkeyCode/monkeyai/backend/internal/storage/postgres/kb"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
)

type delayedIndex struct {
	kbstore.ExternalIndex
	points      map[string]kbstore.Point
	unavailable bool
	afterWrite  func()
}

func (i *delayedIndex) Prepare(context.Context, kbstore.Scope) error { return nil }
func (i *delayedIndex) Upsert(_ context.Context, _ kbstore.Scope, points []kbstore.Point) error {
	for _, p := range points {
		i.points[p.ID] = p
	}
	if i.afterWrite != nil {
		i.afterWrite()
	}
	return context.DeadlineExceeded
}
func (i *delayedIndex) Exists(context.Context, kbstore.Scope, []string) (map[string]kbstore.Point, error) {
	if i.unavailable {
		return nil, context.DeadlineExceeded
	}
	return i.points, nil
}
func TestExternalResume(t *testing.T) {
	for _, lost := range []bool{false, true} {
		t.Run(map[bool]string{true: "失租", false: "确认超时"}[lost], func(t *testing.T) {
			ctx := t.Context()
			pool, actor := kbTestPool(t)
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			if err = pgkb.Index(tx, true).PreparePoints(ctx, "isolated"); err != nil {
				t.Fatal(err)
			}
			if err = tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			s, book, doc := seedLearningKB(t, pool, actor, OperationLearn, "pending")
			if _, err = pool.Exec(ctx, "UPDATE knowledge_base_learning_jobs SET document_id=$1 WHERE kb_id=$2", doc, book); err != nil {
				t.Fatal(err)
			}
			remote := &delayedIndex{unavailable: !lost, points: map[string]kbstore.Point{}}
			if lost {
				remote.afterWrite = func() {
					if _, e := pool.Exec(ctx, "UPDATE knowledge_base_learning_jobs SET locked_at=now()-interval '6 minutes' WHERE kb_id=$1", book); e != nil {
						t.Fatal(e)
					}
				}
			}
			s.external = &kbstore.ExternalConfig{Namespace: "isolated", Index: remote}
			calls := 0
			s.models = callbackEmbedder(func(context.Context, string, string) (model.EmbeddingResult, error) {
				calls++
				if lexicalSearchCount(t, pool, book, "old") != 1 {
					t.Fatal("模型调用前全文未发布")
				}
				return model.EmbeddingResult{Vector: []float64{1, 2, 3}}, nil
			})
			worked, err := s.runLearningJob(ctx)
			if !worked || (!lost && !errors.Is(err, kbstore.ErrExternal)) {
				t.Fatalf("首次领取或外部失败不符: %v", err)
			}
			chunks, err := s.ListChunks(ctx, doc)
			if err != nil || len(chunks) != 1 || chunks[0].Bool("has_vector") {
				t.Fatalf("旧尝试提前发布: %v", err)
			}
			remote.unavailable = false
			remote.afterWrite = nil
			if _, err = pool.Exec(ctx, "UPDATE knowledge_base_learning_jobs SET available_at=now() WHERE kb_id=$1", book); err != nil {
				t.Fatal(err)
			}
			if ok, e := s.runLearningJob(ctx); !ok || e != nil {
				t.Fatalf("续跑失败: %v", e)
			}
			chunks, err = s.ListChunks(ctx, doc)
			if err != nil || len(chunks) != 1 || !chunks[0].Bool("has_vector") || calls != 1 || len(remote.points) != 1 {
				t.Fatalf("接管既有点失败: 调用=%d 点=%d err=%v", calls, len(remote.points), err)
			}
		})
	}
}
