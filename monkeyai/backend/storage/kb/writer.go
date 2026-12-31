package kb

import "context"

type Metadata struct {
	Title, SourceType  string
	FileName, MimeType *string
	SizeBytes          int64
}

// Writer 只绑定当前更新操作锁定的库、文档和版本。
type Writer interface {
	UpdateBody(context.Context, Metadata, string) (int64, error)
	UpdateMetadata(context.Context, Metadata) (int64, error)
	CancelLearning(context.Context) error
	DeleteChunks(context.Context) error
	EnqueueLearning(context.Context) error
}

type EditTx interface {
	AccessReader
	LockTarget(ctx context.Context, docID, actor string) (KnowledgeBase, string, error)
	LockDocument(context.Context) (Document, Writer, error)
	AuditUpdate(context.Context) (Document, error)
}
