package kb

import "time"

type CatalogEntry struct {
	KnowledgeBase
	Name, Description string
}

type ResourceState struct {
	KnowledgeBase
	Revision           int32
	EmbeddingModelID   *string
	EmbeddingDimension *int32
}

type Resource struct {
	ResourceState
	Name, Description, CreatedBy string
	FusionConfig                 []byte
	CreatedAt, UpdatedAt         time.Time
	AvatarKey                    string
}

type ResourceFilter struct {
	Ownership, Search, Cursor string
	Enabled                   *bool
	TagIDs                    []string
	Limit                     int
}

type ResourceCreate struct {
	ID, ActorID        *string
	OwnershipType      string
	Name, Description  *string
	Enabled            *bool
	EmbeddingModelID   *string
	EmbeddingDimension *int32
	FusionConfig       []byte
}

// Set 为 false 时不更新；已设置但 Value 为 nil 时写入 SQL NULL。
type ResourceField[T any] struct {
	Set   bool
	Value *T
}

type ResourcePatch struct {
	Name, Description  ResourceField[string]
	Enabled            ResourceField[bool]
	EmbeddingModelID   ResourceField[string]
	EmbeddingDimension ResourceField[int32]
	FusionConfig       []byte // nil 表示未提供，JSON null 则是显式值。
}
