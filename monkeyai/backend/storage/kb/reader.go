package kb

import (
	"context"
	"time"
)

type KnowledgeBase struct {
	ID, OwnershipType, OwnerUserID string
	Enabled                        bool
}

type DocumentState struct {
	ID, KBID, NodeType, Status string
	ParentID                   *string
	Revision, ChunkCount       int32
}

type Document struct {
	ID, KBID, NodeType, Title, SourceType, Content, Status                string
	ParentID, FileName, MimeType, FileType, ErrorMessage, UpdatedByUserID *string
	Position                                                              float64
	SizeBytes                                                             int64
	ChunkCount, Revision                                                  int32
	CreatedAt, UpdatedAt                                                  time.Time
	LearnedAt, ContentUpdatedAt                                           *time.Time
	HasOriginal                                                           bool
}

type AccessReader interface {
	ActorActive(ctx context.Context, actor string) (bool, error)
	CanUseSystem(ctx context.Context, actor string) (bool, error)
	ContentAccess(ctx context.Context, actor, kbID string) (int32, error)
}

type ReadView interface {
	AccessReader
	ActorRole(ctx context.Context, actor string) (role, status string, err error)
	KnowledgeBase(ctx context.Context, id string) (KnowledgeBase, error)
	Reader(kbID, docID string) Reader
}

// Reader 只在当前快照内有效，调用者不能更换已授权目标。
type Reader interface {
	Document(context.Context) (Document, error)
}
