package kb

import (
	"context"
	"errors"
	"math"
)

type Scope struct {
	Namespace, KBID, ModelID, Generation string
	Dimension                            int
}
type Point struct {
	ID, ChunkID, Version, FileType string
	Vector                         []float64
}
type Hit struct {
	KBID, ChunkID, Version, PointID, Generation, ModelID string
	Score                                                float64
}
type TextQuery struct {
	KBID             string
	Terms, FileTypes []string
	Limit            int
}
type VectorQuery struct {
	Scope     Scope
	Vector    []float64
	FileTypes []string
	Limit     int
}
type ExternalIndex interface {
	Prepare(context.Context, Scope) error
	Upsert(context.Context, Scope, []Point) error
	Exists(context.Context, Scope, []string) (map[string]Point, error)
	Search(context.Context, VectorQuery) ([]Hit, error)
	Delete(context.Context, Scope, []string) error
	Scroll(context.Context, Scope, string, int) ([]string, string, error)
}
type ExternalConfig struct {
	Namespace    string
	Index        ExternalIndex
	ReadDisabled bool
}
type PendingPoint struct {
	Point
	Content, JobID string
	Attempt        int32
}
type Garbage struct {
	ID    string
	Scope Scope
}

var ErrStale = errors.New("向量发布任务或目标已失效")

func FilterPoints(scope Scope, hits []Hit) []Hit {
	out := make([]Hit, 0, len(hits))
	for _, h := range hits {
		if h.PointID != "" && h.KBID == scope.KBID && h.ModelID == scope.ModelID && h.Generation == scope.Generation && h.Version == h.ChunkID && h.Version != "" {
			out = append(out, h)
		}
	}
	return out
}
func ValidateVector(v []float64, dim int) error {
	if dim < 1 || len(v) != dim {
		return errors.New("向量维度不匹配")
	}
	for _, n := range v {
		if math.IsNaN(n) || math.IsInf(n, 0) || math.Abs(n) > math.MaxFloat32 {
			return errors.New("向量数值无效")
		}
	}
	return nil
}
