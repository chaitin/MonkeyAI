package kb

import "context"

type Attempt struct {
	ID       string
	Attempts int32
	WorkerID *string
}
type Failure struct {
	ID           string
	Attempts     int32
	WorkerID     *string
	ErrorMessage *string
}
type Job struct {
	ID, KbID              string
	DocumentID            *string
	Operation             string
	Attempts, MaxAttempts int32
	DocumentRevision      *int32
	EmbeddingModelID      *string
	EmbeddingDimension    *int32
}
type Enqueue struct {
	KbID               string
	DocumentID         *string
	Operation          string
	DocumentRevision   *int32
	EmbeddingModelID   *string
	EmbeddingDimension *int32
}
type Binding struct {
	EmbeddingModelID   *string
	EmbeddingDimension *int32
}
type ModelBinding struct {
	ID, EmbeddingModelID string
	EmbeddingDimension   *int32
}
type ModelChoice struct {
	ID        string
	Dimension int32
}
type NewDocument struct {
	ID, KbID, Title, SourceType, Content string
	FileName, MimeType                   *string
	SizeBytes                            int64
	Status, CreatedByUserID              string
	ParentID                             *string
	NodeType                             string
	Position                             float64
	FileType, StorageKey                 *string
}
type Revision struct {
	ID       string
	Revision int32
}
type Author struct {
	ID              string
	UpdatedByUserID *string
}
type Move struct {
	ID       string
	ParentID *string
	Position float64
}
type Siblings struct {
	KbID     string
	ParentID *string
}
type Learned struct {
	ID         string
	ChunkCount int32
}
type LearningError struct {
	ID           string
	ErrorMessage *string
	ChunkCount   int32
}
type ChunkInput struct {
	KbID, DocumentID            string
	ChunkIndex                  int32
	Content                     string
	TokenCount                  *int32
	SearchTokens                string
	Embedding, EmbeddingModelID *string
	Metadata                    string
	HeadingPath                 *string
	PageNo                      *int32
	SourceUrl                   *string
}
type ChunkText struct{ ID, DocumentID, Content, FileType string }
type MissingVectors struct{ KbID, DocumentID, EmbeddingModelID string }
type VectorUpdate struct {
	Embedding, EmbeddingModelID *string
	Metadata, ID                string
}
type LexicalUpdate struct{ SearchTokens, ID string }
type Avatar struct{ ID, AvatarS3Key string }
type ImportTag struct{ Name, CreatedByUserID string }
type ImportActor struct {
	Actor string
	Admin bool
}
type Concurrency struct {
	Value []byte
	Actor *string
}
type IndexCounts struct {
	Total, Learned, Indexed int64
	Jobs                    map[string]map[string]int64
}

type JobConfig interface {
	GetKnowledgeConcurrency(context.Context) ([]byte, error)
	GetKnowledgeModel(context.Context, string) ([]byte, error)
}
type JobQueue interface {
	GetKbEmbedding(context.Context, string) (Binding, error)
	CreateKbLearningJob(context.Context, Enqueue) error
	DocumentStates(context.Context, string) ([]DocumentState, error)
	SetKbDocumentPending(context.Context, string) (int32, error)
	SetKbDocumentVectorLearning(context.Context, string) (int32, error)
	FinishKbDocumentVectorLearning(context.Context, string) error
}
type AttemptLocker interface {
	GetKbLearningJobStatus(context.Context, Attempt) (string, error)
}
type VectorWriter interface {
	UpdateKbChunkVector(context.Context, VectorUpdate) error
}
