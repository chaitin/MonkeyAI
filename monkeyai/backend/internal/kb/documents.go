package kb

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/identity"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	pgkb "github.com/chaitin/MonkeyCode/monkeyai/backend/internal/storage/postgres/kb"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"

	"github.com/jackc/pgx/v5"
)

const (
	documentDefaultPageSize = 20
	documentMaxPageSize     = 100
	documentMaxPage         = 1000000
)

var documentStatuses = []string{"pending", "learning", "learned", "failed"}
var documentSourceTypes = []string{"text", "file", "url"}

type DocumentInput struct {
	imported      *importContext
	resultContext string
	ClearContent  bool       `json:"clear_content,omitempty"`
	FileType      string     `json:"file_type,omitempty"`
	edits         []textEdit // Internal MCP edits, applied only after locking and authorization.

	ExpectedRevision int64   `json:"expected_revision,omitempty"`
	KbID             string  `json:"kb_id"`
	ParentID         *string `json:"parent_id"`
	NodeType         string  `json:"node_type"`
	Title            string  `json:"title"`
	SourceType       string  `json:"source_type"`
	Content          string  `json:"content"`
	FileName         string  `json:"file_name"`
	MimeType         string  `json:"mime_type"`
	SizeBytes        int64   `json:"size_bytes"`
}

type MoveDocumentInput struct {
	ExpectedRevision int64   `json:"expected_revision,omitempty"`
	ParentID         *string `json:"parent_id"`
	PrevID           string  `json:"prev_id"`
	NextID           string  `json:"next_id"`
}

type DocumentListFilter struct {
	Query      string
	Status     string
	SourceType string
	Page       int
	PageSize   int
}

type DocumentPage struct {
	Items      []resource.Object `json:"items"`
	TotalCount int               `json:"total_count"`
	Page       int               `json:"page"`
	PageSize   int               `json:"page_size"`
}

type SearchInput struct {
	FileTypes []string       `json:"file_types,omitempty"`
	KbIDs     []string       `json:"kb_ids"`
	Query     string         `json:"query"`
	TopK      int            `json:"top_k"`
	Filters   map[string]any `json:"filters"`
}

func optionalString(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func embeddingBindingTarget(modelID *string, dimension *int32) (string, int) {
	targetModel := ""
	if modelID != nil {
		targetModel = strings.TrimSpace(*modelID)
	}
	targetDimension := 0
	if dimension != nil {
		targetDimension = int(*dimension)
	}
	return targetModel, targetDimension
}

func readDocument(ctx context.Context, v pgkb.View, kbID, id string) (resource.Object, error) {
	d, err := v.Reader(kbID, id).Document(ctx)
	if err != nil {
		return nil, err
	}
	return documentFields(d), nil
}

func (s *Service) GetDocument(ctx context.Context, id string) (resource.Object, error) {
	var doc resource.Object
	err := catalogStore{s.store.Pool}.Snapshot(ctx, func(v catalogView) error {
		kbID, err := v.DocumentKB(ctx, id)
		if err != nil {
			return err
		}
		doc, err = readDocument(ctx, v, kbID, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return doc, nil
}

func (s *Service) ListDocuments(ctx context.Context, kbID string) ([]resource.Object, error) {
	items, err := pgkb.Live(s.store.Pool).ListKbDocuments(ctx, kbID)
	if err != nil {
		return nil, err
	}
	return buildDocumentTree(items), nil
}

func (s *Service) ListChunks(ctx context.Context, documentID string) ([]resource.Object, error) {
	q := pgkb.Live(s.store.Pool)
	if s.external != nil {
		q = pgkb.External(s.store.Pool)
	}
	return resource.DecodeObjects(q.ListKbChunks(ctx, documentID))
}

func (s *Service) GetAccessibleDocument(ctx context.Context, userID, documentID string) (resource.Object, error) {
	return s.memberLookup(ctx, userID, nil, documentID, readDocument)
}

func (s *Service) GetAccessibleDocumentInKB(ctx context.Context, userID, kbID, documentID string) (resource.Object, error) {
	return s.memberLookup(ctx, userID, &kbID, documentID, readDocument)
}

func (s *Service) memberLookup(ctx context.Context, actor string, parent *string, id string,
	read func(context.Context, pgkb.View, string, string) (resource.Object, error)) (resource.Object, error) {
	if actor == "" || id == "" {
		return nil, resource.NotFound
	}
	var kbID string
	if parent != nil {
		kbID = strings.TrimSpace(*parent)
		if err := checkDocumentKB(ctx, kbID); err != nil {
			return nil, err
		}
	}
	var doc resource.Object
	err := catalogStore{s.store.Pool}.Snapshot(ctx, func(v catalogView) error {
		var err error
		if parent == nil {
			kbID, err = v.DocumentKB(ctx, id)
			if err != nil {
				return err
			}
		}
		if err := requireMemberRead(ctx, v, actor, kbID); err != nil {
			return err
		}
		doc, err = read(ctx, v, kbID, id)
		return err
	})
	if err != nil {
		return nil, documentLookupError(ctx, err)
	}
	return doc, nil
}

func documentLookupError(ctx context.Context, err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return documentError(ctx, resource.NotFound.WithCause(err))
	}
	return err
}

func (s *Service) ListAccessibleDocuments(ctx context.Context, userID, kbID string, filter DocumentListFilter) (DocumentPage, error) {
	kbID = strings.TrimSpace(kbID)
	var items []kbstore.Document
	err := catalogStore{s.store.Pool}.Snapshot(ctx, func(v catalogView) error {
		if err := requireMemberRead(ctx, v, userID, kbID); err != nil {
			return documentLookupError(ctx, err)
		}
		var err error
		items, err = v.ListKbDocuments(ctx, kbID)
		return err
	})
	if err != nil {
		return DocumentPage{}, err
	}
	if strings.TrimSpace(filter.Query) == "" && strings.TrimSpace(filter.Status) == "" && strings.TrimSpace(filter.SourceType) == "" && filter.Page == 0 && filter.PageSize == 0 {
		tree := s.agentDocumentTree(buildDocumentTree(items))
		return DocumentPage{Items: tree, TotalCount: len(tree), Page: 1, PageSize: len(tree)}, nil
	}
	return s.filterDocumentPage(items, filter)
}

func (s *Service) filterDocumentPage(items []kbstore.Document, filter DocumentListFilter) (DocumentPage, error) {
	normalized, err := normalizeDocumentListFilter(filter)
	if err != nil {
		return DocumentPage{}, err
	}
	query := strings.ToLower(normalized.Query)
	filtered := make([]kbstore.Document, 0, len(items))
	for _, item := range items {
		if normalized.Status != "" && item.Status != normalized.Status {
			continue
		}
		if normalized.SourceType != "" && item.SourceType != normalized.SourceType {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(item.Title), query) && !strings.Contains(strings.ToLower(deref(item.FileName)), query) {
			continue
		}
		filtered = append(filtered, item)
	}
	selected := resource.PageSlice(filtered, normalized.Page, normalized.PageSize)
	out := make([]resource.Object, 0, len(selected))
	for _, item := range selected {
		out = append(out, s.agentDocumentSummary(documentListFields(item)))
	}
	return DocumentPage{
		Items:      out,
		TotalCount: len(filtered),
		Page:       normalized.Page,
		PageSize:   normalized.PageSize,
	}, nil
}

func normalizeDocumentListFilter(filter DocumentListFilter) (DocumentListFilter, error) {
	filter.Query = strings.TrimSpace(filter.Query)
	filter.Status = strings.ToLower(strings.TrimSpace(filter.Status))
	filter.SourceType = strings.ToLower(strings.TrimSpace(filter.SourceType))
	if filter.Status != "" && !containsString(documentStatuses, filter.Status) {
		return DocumentListFilter{}, resource.Invalid("status 必须为 pending、learning、learned 或 failed")
	}
	if filter.SourceType != "" && !containsString(documentSourceTypes, filter.SourceType) {
		return DocumentListFilter{}, resource.Invalid("source_type 必须为 text、file 或 url")
	}
	if filter.Page == 0 {
		filter.Page = 1
	}
	if filter.Page < 1 || filter.Page > documentMaxPage {
		return DocumentListFilter{}, resource.Invalid("page 无效")
	}
	if filter.PageSize == 0 {
		filter.PageSize = documentDefaultPageSize
	}
	if filter.PageSize < 1 || filter.PageSize > documentMaxPageSize {
		return DocumentListFilter{}, resource.Invalid("page_size 无效")
	}
	return filter, nil
}

func (s *Service) CreateUserDocument(ctx context.Context, userID string, input DocumentInput) (resource.Object, error) {
	return s.createDocument(ctx, userID, input, true)
}
func (s *Service) UpdateUserDocument(ctx context.Context, userID, documentID string, input DocumentInput) (resource.Object, error) {
	return s.cases.UpdateDocument(ctx, updateInput{actor: userID, id: documentID, changes: input})
}
func (s *Service) DeleteUserDocument(ctx context.Context, userID, documentID string) error {
	return s.deleteDocument(ctx, nil, documentID, userID, 0)
}

func (s *Service) CreateDocument(ctx context.Context, actor string, input DocumentInput) (resource.Object, error) {
	return s.createDocument(ctx, actor, input, false)
}
func (s *Service) createDocument(ctx context.Context, actor string, input DocumentInput, personal bool) (resource.Object, error) {
	if input.FileType != "" {
		return nil, resource.Invalid("file_type 由服务端确定")
	}
	input.KbID = strings.TrimSpace(input.KbID)
	input.Title = strings.TrimSpace(input.Title)
	input.SourceType = strings.TrimSpace(input.SourceType)
	if input.KbID == "" || input.Title == "" {
		return nil, resource.Invalid("知识库和文档标题不能为空")
	}
	if input.SourceType == "" {
		input.SourceType = "text"
	}
	if input.SourceType != "text" && input.SourceType != "file" && input.SourceType != "url" {
		return nil, resource.Invalid("文档来源类型无效")
	}
	if input.imported == nil && input.SourceType != "text" {
		return nil, resource.Invalid("正文创建接口仅支持 source_type=text；上传文件请使用文件导入接口，暂不支持链接导入")
	}
	if len(input.Content) > importContentLimit || !utf8.ValidString(input.Content) || strings.ContainsRune(input.Content, 0) {
		return nil, resource.Invalid("正文必须为 UTF-8 且不超过 16 MiB")
	}
	if input.SizeBytes <= 0 {
		input.SizeBytes = int64(len(input.Content))
	}
	if strings.TrimSpace(input.NodeType) != "folder" && strings.TrimSpace(input.Content) == "" {
		return nil, resource.Invalid("文档内容不能为空")
	}
	tx, err := s.store.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer rollback(ctx, tx, input.KbID)
	queries := pgkb.New(tx)
	book, err := pgkb.New(tx).LockResourceState(ctx, input.KbID)
	if err != nil {
		return nil, err
	}
	if personal {
		if err = checkLockedWrite(ctx, tx, book.KnowledgeBase, actor); err != nil {
			return nil, err
		}
	}
	if input.imported != nil {
		c := *input.imported
		if c.KB != input.KbID || c.Actor != actor {
			return nil, resource.NotFound
		}
		if err = s.importAccessTx(ctx, tx, c); err != nil {
			return nil, err
		}
		exists, err := importExists(ctx, tx, c)
		if err != nil {
			return nil, err
		}
		if exists {
			return readDocument(ctx, pgkb.Read(tx), c.KB, c.DocumentID)
		}
		if _, _, _, err = s.storage.(ImportStorage).OriginalInfo(ctx, c.Key); err != nil {
			return nil, resource.Invalid("原文件不存在，请重新上传").WithCause(err)
		}
		if _, err = validateImportText([]byte(input.Content)); err != nil {
			return nil, err
		}
		if !textFileType(c.Type) {
			result, e := s.verifyImport(input.resultContext, "result")
			if e != nil {
				return nil, e
			}
			if result.ID != c.ID || result.DocumentID != c.DocumentID || result.KB != c.KB || result.Actor != c.Actor || result.Type != c.Type || result.Hash != convertedHash(input.Content) {
				return nil, resource.Invalid("转换结果无效或已修改")
			}
		}
	}
	binding, err := queries.GetKbEmbedding(ctx, input.KbID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, resource.NotFound
		}
		return nil, err
	}

	nodeType := strings.TrimSpace(input.NodeType)
	if nodeType == "" {
		nodeType = "document"
	}
	if nodeType != "document" && nodeType != "folder" {
		return nil, resource.Invalid("节点类型无效")
	}
	parentID, err := normalizeParentID(input.ParentID)
	if err != nil {
		return nil, err
	}
	if parentID != nil {
		if err := checkParent(ctx, tx, input.KbID, *parentID); err != nil {
			return nil, err
		}
	}
	position, err := queries.NextKbDocumentPosition(ctx, kbstore.Siblings{KbID: input.KbID, ParentID: parentID})
	if err != nil {
		return nil, err
	}
	status := "pending"
	if nodeType == "folder" {
		status = "learned"
		input.SourceType = "text"
		input.Content = ""
		input.SizeBytes = 0
	}
	id := resource.ID()
	fileType := "md"
	var storageKey *string
	if nodeType == "folder" {
		fileType = ""
	}
	if input.imported != nil {
		id = input.imported.DocumentID
		fileType = input.imported.Type
		storageKey = &input.imported.Key
	}
	if err = queries.CreateKbDocument(ctx, kbstore.NewDocument{
		ID:              id,
		FileType:        optionalString(fileType),
		StorageKey:      storageKey,
		KbID:            input.KbID,
		Title:           input.Title,
		SourceType:      input.SourceType,
		Content:         input.Content,
		FileName:        optionalString(input.FileName),
		MimeType:        optionalString(input.MimeType),
		SizeBytes:       input.SizeBytes,
		Status:          status,
		CreatedByUserID: actor,
		ParentID:        parentID,
		NodeType:        nodeType,
		Position:        position,
	}); err != nil {
		return nil, err
	}
	if nodeType != "folder" {
		revision, err := pgkb.New(tx).DocumentRevision(ctx, input.KbID, id)
		if err != nil {
			return nil, err
		}
		targetModel, targetDimension := embeddingBindingTarget(binding.EmbeddingModelID, binding.EmbeddingDimension)
		if err = createKbDocumentJob(ctx, queries, input.KbID, id, OperationLearn, revision, targetModel, targetDimension); err != nil {
			return nil, err
		}
	}
	if err = recordContentChange(ctx, tx, actor, input.KbID, id, "create"); err != nil {
		return nil, err
	}
	doc, err := readDocument(ctx, pgkb.Read(tx), input.KbID, id)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	if input.imported != nil {
		doc["import_created"] = true
	}
	return doc, nil
}

// 单目标写入先锁库，再按实际归属锁文档，最后才能锁学习任务。
func lockDocumentKB(ctx context.Context, tx pgx.Tx, kbID string) error {
	if kbID == "" {
		return pgx.ErrNoRows
	}
	_, err := pgkb.New(tx).LockResourceState(ctx, kbID)
	return err
}

func lockDocument(ctx context.Context, tx pgx.Tx, kbID, id string) (kbstore.DocumentState, error) {
	if err := lockDocumentKB(ctx, tx, kbID); err != nil {
		return kbstore.DocumentState{}, err
	}
	return pgkb.New(tx).LockDocumentState(ctx, kbID, id)
}

func lockDocumentTarget(ctx context.Context, tx pgx.Tx, expected *string, id string) (kbstore.DocumentState, error) {
	if expected != nil {
		if err := checkDocumentKB(ctx, *expected); err != nil {
			return kbstore.DocumentState{}, err
		}
		return lockDocument(ctx, tx, *expected, id)
	}
	kbID, err := pgkb.New(tx).DocumentKB(ctx, id)
	if err != nil {
		return kbstore.DocumentState{}, err
	}
	return lockDocument(ctx, tx, kbID, id)
}

func (s *Service) UpdateDocument(ctx context.Context, id string, input DocumentInput) (resource.Object, error) {
	in := updateInput{id: id, changes: input}
	if _, ok := identity.UserFromContext(ctx); ok {
		return s.cases.UpdateAdminDocument(ctx, in)
	}
	return s.cases.updateInternalDocument(ctx, in)
}

func (s *Service) DeleteDocument(ctx context.Context, id string) error {
	return s.deleteDocument(ctx, nil, id, "", 0)
}
func (s *Service) deleteDocument(ctx context.Context, kbID *string, id, actor string, expected int64) error {
	tx, err := s.store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer rollback(ctx, tx, id)
	queries := pgkb.New(tx)
	current, err := lockDocumentTarget(ctx, tx, kbID, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return documentError(ctx, resource.NotFound.WithCause(err))
		}
		return err
	}
	if err = requireContentWrite(ctx, tx, current.KBID, actor); err != nil {
		return err
	}
	if err = requireDocumentVersion(ctx, tx, current, actor, expected); err != nil {
		return err
	}
	children, err := queries.CountKbDocumentChildren(ctx, &id)
	if err != nil {
		return err
	}
	if children > 0 {
		return resource.Invalid("请先移走或删除文件夹中的内容")
	}
	if err = queries.CancelKbLearningJobsByDocument(ctx, &id); err != nil {
		return err
	}
	if err = queries.DeleteKbChunksByDocument(ctx, id); err != nil {
		return err
	}
	deleted, err := queries.SoftDeleteKbDocument(ctx, id)
	if err != nil {
		return err
	}
	if deleted == 0 {
		return resource.NotFound
	}
	if err = recordContentChange(ctx, tx, actor, current.KBID, id, "delete"); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Service) RestudyDocument(ctx context.Context, id string) (resource.Object, error) {
	return s.restudyDocument(ctx, nil, id, "")
}
func (s *Service) restudyDocument(ctx context.Context, kbID *string, id, actor string) (resource.Object, error) {
	tx, err := s.store.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer rollback(ctx, tx, id)
	queries := pgkb.New(tx)
	document, err := lockDocumentTarget(ctx, tx, kbID, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, documentError(ctx, resource.NotFound.WithCause(err))
		}
		return nil, err
	}
	if err = requireContentWrite(ctx, tx, document.KBID, actor); err != nil {
		return nil, err
	}
	if document.NodeType == "folder" {
		return nil, resource.Invalid("文件夹不能执行学习任务")
	}
	if err = queries.CancelKbLearningJobsByDocument(ctx, &id); err != nil {
		return nil, err
	}
	binding, err := queries.GetKbEmbedding(ctx, document.KBID)
	if err != nil {
		return nil, err
	}
	modelID, dimension := embeddingBindingTarget(binding.EmbeddingModelID, binding.EmbeddingDimension)
	// Explicit restudy rebuilds from source, including image descriptions and
	// chunk boundaries. Model lifecycle jobs still reuse existing chunks.
	if err = queries.DeleteKbChunksByDocument(ctx, id); err != nil {
		return nil, err
	}
	revision, err := queries.SetKbDocumentPending(ctx, id)
	if err != nil {
		return nil, err
	}
	if err = createKbDocumentJob(ctx, queries, document.KBID, id, OperationRelearn, revision, modelID, dimension); err != nil {
		return nil, err
	}
	doc, err := readDocument(ctx, pgkb.Read(tx), document.KBID, id)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return doc, nil
}

func (s *Service) SearchLearnedWithResponse(ctx context.Context, userID string, input SearchInput) (SearchResponse, error) {
	accessible, err := s.ListAccessible(ctx, userID)
	if err != nil {
		return SearchResponse{}, err
	}
	normalized, err := normalizeSearchInput(input)
	if err != nil {
		return SearchResponse{}, err
	}
	accessibleIDs := make(map[string]struct{}, len(accessible))
	for _, item := range accessible {
		accessibleIDs[item.String("id")] = struct{}{}
	}
	for _, id := range normalized.KbIDs {
		if _, ok := accessibleIDs[id]; !ok {
			return SearchResponse{}, resource.NotFound
		}
	}
	ids := learnedKBIDs(accessible)
	if len(ids) == 0 {
		return emptySearchResponse(normalized), nil
	}
	if len(normalized.KbIDs) > 0 {
		allowed := map[string]bool{}
		for _, id := range ids {
			allowed[id] = true
		}
		for _, id := range normalized.KbIDs {
			if !allowed[id] {
				return SearchResponse{}, resource.NotFound
			}
		}
	} else {
		normalized.KbIDs = ids
	}
	return s.searchWithPermissionRecheck(ctx, userID, accessible, normalized, true)
}

func (s *Service) SearchWithResponse(ctx context.Context, userID string, input SearchInput) (SearchResponse, error) {
	accessible, err := s.ListAccessible(ctx, userID)
	if err != nil {
		return SearchResponse{}, err
	}
	return s.searchWithPermissionRecheck(ctx, userID, accessible, input, false)
}

func normalizeSearchInput(input SearchInput) (SearchInput, error) {
	query := strings.TrimSpace(input.Query)
	if query == "" {
		return SearchInput{}, resource.Invalid("检索问题不能为空")
	}
	if utf8.RuneCountInString(query) > 4000 {
		return SearchInput{}, resource.Invalid("检索问题不能超过 4000 个字符")
	}
	topK := input.TopK
	if topK <= 0 {
		topK = defaultSearchResultSize
	}
	if topK > 20 {
		return SearchInput{}, resource.Invalid("top_k 必须在 1—20 之间")
	}
	for _, typ := range input.FileTypes {
		if !imageFileType(typ) {
			return SearchInput{}, resource.Invalid("file_types 仅支持 jpg、png、webp")
		}
	}
	input.FileTypes = uniqueStrings(input.FileTypes)
	input.Query = query
	input.TopK = topK
	return input, nil
}

func learnedKBIDs(items []resource.Object) []string {
	ids := make([]string, 0, len(items))
	for _, item := range items {
		id := item.String("id")
		if id == "" || objectInt64(item["indexed_count"]) <= 0 {
			continue
		}
		ids = append(ids, id)
	}
	return ids
}

func objectInt64(value any) int64 {
	switch v := value.(type) {
	case int:
		return int64(v)
	case int32:
		return int64(v)
	case int64:
		return v
	case uint:
		return int64(v)
	case uint32:
		return int64(v)
	case uint64:
		if v > uint64(^uint64(0)>>1) {
			return 0
		}
		return int64(v)
	case float32:
		return int64(v)
	case float64:
		return int64(v)
	default:
		return 0
	}
}

func floatValue(value any) float64 {
	switch v := value.(type) {
	case float64:
		return v
	case float32:
		return float64(v)
	case int64:
		return float64(v)
	case int:
		return float64(v)
	default:
		return 0
	}
}

// RestudyDocuments reports per-document failures without retrying successful items.
func (s *Service) RestudyDocuments(ctx context.Context, kbID string, ids []string) (BatchDocumentResult, error) {
	return s.restudyDocuments(ctx, kbID, ids, "")
}

func (s *Service) restudyDocuments(ctx context.Context, kbID string, ids []string, actor string) (BatchDocumentResult, error) {
	if strings.TrimSpace(kbID) == "" {
		return BatchDocumentResult{}, resource.Invalid("kb_id 必填")
	}
	ids, err := normalizeBatchIDs(ids)
	if err != nil {
		return BatchDocumentResult{}, err
	}
	if actor != "" {
		// 批量预检只持有短事务，各文档仍分别在自己的写事务中复核权限。
		if err := pgx.BeginFunc(ctx, s.store.Pool, func(tx pgx.Tx) error {
			return requireContentWrite(ctx, tx, kbID, actor)
		}); err != nil {
			return BatchDocumentResult{}, err
		}
		for _, id := range ids {
			if _, err := s.memberLookup(ctx, actor, &kbID, id, readNode); err != nil {
				return BatchDocumentResult{}, err
			}
		}
	}
	result := BatchDocumentResult{Succeeded: []string{}, Failed: []BatchDocumentFailure{}}
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		_, err := s.restudyDocument(ctx, &kbID, id, actor)
		if err != nil {
			result.Failed = append(result.Failed, BatchDocumentFailure{ID: id, Reason: resource.AsError(err).Error()})
			continue
		}
		result.Succeeded = append(result.Succeeded, id)
	}
	return result, nil
}
