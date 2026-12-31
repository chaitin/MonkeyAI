package kb

import (
	"context"
	"errors"
	"strings"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	pgkb "github.com/chaitin/MonkeyCode/monkeyai/backend/internal/storage/postgres/kb"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"

	"github.com/jackc/pgx/v5"
)

func buildDocumentTree(items []kbstore.Document) []resource.Object {
	nodes := make(map[string]resource.Object, len(items))
	for _, d := range items {
		nodes[d.ID] = documentListFields(d)
	}
	roots := make([]resource.Object, 0)
	for _, d := range items {
		node := nodes[d.ID]
		parent := nodes[deref(d.ParentID)]
		if parent == nil {
			roots = append(roots, node)
			continue
		}
		children, _ := parent["children"].([]resource.Object)
		parent["children"] = append(children, node)
	}
	return roots
}

func publicDocumentTree(items []resource.Object) []resource.Object {
	out := make([]resource.Object, 0, len(items))
	for _, item := range items {
		node := publicDocumentSummary(item)
		raw, _ := item["children"].([]resource.Object)
		node["children"] = publicDocumentTree(raw)
		out = append(out, node)
	}
	return out
}

func normalizeParentID(value *string) (*string, error) {
	if value == nil {
		return nil, nil
	}
	id := strings.TrimSpace(*value)
	if id == "" {
		return nil, nil
	}
	return &id, nil
}

func (s *Service) MoveDocument(ctx context.Context, kbID, id string, input MoveDocumentInput) (resource.Object, error) {
	return s.moveDocument(ctx, kbID, id, input, "")
}
func (s *Service) moveDocument(ctx context.Context, kbID, id string, input MoveDocumentInput, actor string) (resource.Object, error) {
	if err := checkDocumentKB(ctx, kbID); err != nil {
		return nil, err
	}
	tx, err := s.store.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer rollback(ctx, tx, id)
	queries := pgkb.New(tx)
	current, err := lockDocument(ctx, tx, kbID, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, documentError(ctx, resource.NotFound.WithCause(err))
	}
	if err != nil {
		return nil, err
	}
	if err = requireContentWrite(ctx, tx, kbID, actor); err != nil {
		return nil, err
	}
	if err = requireDocumentVersion(ctx, tx, current, actor, input.ExpectedRevision); err != nil {
		return nil, err
	}
	parentID, err := normalizeParentID(input.ParentID)
	if err != nil {
		return nil, err
	}
	nodes, err := queries.DocumentStates(ctx, kbID)
	if err != nil {
		return nil, err
	}
	if parentID != nil {
		if *parentID == id || documentDescendsFrom(documentParents(nodes), *parentID, id) {
			return nil, resource.Invalid("不能移动到自身或子节点下")
		}
		if err := checkParent(ctx, tx, kbID, *parentID); err != nil {
			return nil, err
		}
	}
	position, err := documentMovePosition(ctx, tx, kbID, parentID, input.PrevID, input.NextID)
	if err != nil {
		return nil, err
	}
	if err = queries.MoveKbDocument(ctx, kbstore.Move{ID: id, ParentID: parentID, Position: position}); err != nil {
		return nil, err
	}
	if err = bumpDocumentVersion(ctx, tx, current); err != nil {
		return nil, err
	}
	if err = recordContentChange(ctx, tx, actor, kbID, id, "move"); err != nil {
		return nil, err
	}
	doc, err := readDocument(ctx, pgkb.Read(tx), kbID, id)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return doc, nil
}

func readNode(ctx context.Context, v pgkb.View, kbID, id string) (resource.Object, error) {
	node, err := v.DocumentNode(ctx, kbID, id)
	if err != nil {
		return nil, err
	}
	return resource.Object{"node_type": node.NodeType}, nil
}

func checkParent(ctx context.Context, tx pgx.Tx, kbID, id string) error {
	node, err := pgkb.New(tx).DocumentNode(ctx, kbID, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return resource.Invalid("父节点不存在").WithCause(err)
	}
	if err != nil {
		return err
	}
	if node.NodeType != "folder" {
		return resource.Invalid("只能放到文件夹下")
	}
	return nil
}

func documentParents(items []kbstore.DocumentState) map[string]string {
	parents := map[string]string{}
	for _, item := range items {
		parents[item.ID] = deref(item.ParentID)
	}
	return parents
}

func documentDescendsFrom(parents map[string]string, nodeID, ancestorID string) bool {
	seen := map[string]bool{}
	for nodeID != "" && !seen[nodeID] {
		if nodeID == ancestorID {
			return true
		}
		seen[nodeID] = true
		nodeID = parents[nodeID]
	}
	return false
}

func documentMovePosition(ctx context.Context, tx pgx.Tx, kbID string, parentID *string, prevID, nextID string) (float64, error) {
	prevID = strings.TrimSpace(prevID)
	nextID = strings.TrimSpace(nextID)
	var prev, next float64
	var hasPrev, hasNext bool
	if prevID != "" {
		item, err := siblingPosition(ctx, tx, kbID, parentID, prevID)
		if err != nil {
			return 0, err
		}
		prev, hasPrev = item, true
	}
	if nextID != "" {
		item, err := siblingPosition(ctx, tx, kbID, parentID, nextID)
		if err != nil {
			return 0, err
		}
		next, hasNext = item, true
	}
	switch {
	case hasPrev && hasNext:
		return (prev + next) / 2, nil
	case hasPrev:
		return prev + 1000, nil
	case hasNext:
		return next - 1000, nil
	default:
		return pgkb.New(tx).NextKbDocumentPosition(ctx, kbstore.Siblings{KbID: kbID, ParentID: parentID})
	}
}

func siblingPosition(ctx context.Context, tx pgx.Tx, kbID string, parentID *string, id string) (float64, error) {
	q := pgkb.New(tx)
	node, err := q.DocumentNode(ctx, kbID, id)
	if errors.Is(err, pgx.ErrNoRows) {
		// 旧接口区分相邻节点不存在和不在同一层级。
		if _, lookupErr := q.DocumentKB(ctx, id); lookupErr != nil {
			return 0, lookupErr
		}
		return 0, resource.Invalid("相邻节点不在同一层级").WithCause(err)
	}
	if err != nil {
		return 0, err
	}
	if deref(node.ParentID) != deref(parentID) {
		return 0, resource.Invalid("相邻节点不在同一层级")
	}
	return node.Position, nil
}

func deref(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func objectFloat(value any) float64 {
	switch typed := value.(type) {
	case float64:
		return typed
	case float32:
		return float64(typed)
	case int:
		return float64(typed)
	case int32:
		return float64(typed)
	case int64:
		return float64(typed)
	default:
		return 0
	}
}

const maxBatchDocuments = 200

// DocumentOperationInput is shared by the native move and delete endpoints.
type DocumentOperationInput struct {
	IDs               []string         `json:"ids"`
	ExpectedRevisions map[string]int64 `json:"expected_revisions,omitempty"`
	ParentID          *string          `json:"parent_id"`
	PrevID            string           `json:"prev_id,omitempty"`
	NextID            string           `json:"next_id,omitempty"`
}

func (s *Service) operateDocuments(ctx context.Context, kbID, action string, input DocumentOperationInput, actor string) (BatchDocumentResult, error) {
	if strings.TrimSpace(kbID) == "" {
		return BatchDocumentResult{}, resource.Invalid("kb_id 必填")
	}
	ids, err := normalizeBatchIDs(input.IDs)
	if err != nil {
		return BatchDocumentResult{}, err
	}
	if action == "move" && (input.PrevID != "" || input.NextID != "") {
		if len(ids) != 1 {
			return BatchDocumentResult{}, resource.Invalid("指定相邻节点排序时只能移动一个内容")
		}
		_, err := s.moveDocument(ctx, kbID, ids[0], MoveDocumentInput{ParentID: input.ParentID, PrevID: input.PrevID, NextID: input.NextID, ExpectedRevision: input.ExpectedRevisions[ids[0]]}, actor)
		if err != nil {
			return BatchDocumentResult{}, err
		}
		return BatchDocumentResult{Succeeded: ids, Failed: []BatchDocumentFailure{}}, nil
	}
	if action == "delete" {
		return s.batchDeleteDocuments(ctx, kbID, ids, actor, input.ExpectedRevisions)
	}
	return s.batchMoveDocuments(ctx, kbID, ids, input.ParentID, actor, input.ExpectedRevisions)
}

type BatchDocumentFailure struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

type BatchDocumentResult struct {
	Succeeded []string               `json:"succeeded"`
	Failed    []BatchDocumentFailure `json:"failed"`
}

func normalizeBatchIDs(ids []string) ([]string, error) {
	seen := map[string]bool{}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	if len(out) == 0 {
		return nil, resource.Invalid("请选择要操作的内容")
	}
	if len(out) > maxBatchDocuments {
		return nil, resource.Invalid("单次最多操作 200 个内容")
	}
	return out, nil
}

func (s *Service) batchDeleteDocuments(ctx context.Context, kbID string, ids []string, actor string, expected map[string]int64) (BatchDocumentResult, error) {
	tx, err := s.store.Pool.Begin(ctx)
	if err != nil {
		return BatchDocumentResult{}, err
	}
	defer rollback(ctx, tx, strings.Join(ids, ","))
	queries := pgkb.New(tx)
	book, err := pgkb.New(tx).LockResourceState(ctx, kbID)
	if err != nil {
		return BatchDocumentResult{}, err
	}
	if err = checkLockedWrite(ctx, tx, book.KnowledgeBase, actor); err != nil {
		return BatchDocumentResult{}, err
	}
	nodes, err := queries.DocumentStates(ctx, kbID)
	if err != nil {
		return BatchDocumentResult{}, err
	}
	byID := map[string]kbstore.DocumentState{}
	children := map[string][]string{}
	for _, node := range nodes {
		id := node.ID
		byID[id] = node
		children[deref(node.ParentID)] = append(children[deref(node.ParentID)], id)
	}
	for _, id := range ids {
		node, exists := byID[id]
		if !exists {
			if actor != "" {
				return BatchDocumentResult{}, resource.NotFound
			}
			continue
		}
		if err = requireDocumentVersion(ctx, tx, node, actor, expected[id]); err != nil {
			return BatchDocumentResult{}, err
		}
	}
	selected := map[string]bool{}
	result := BatchDocumentResult{Succeeded: []string{}, Failed: []BatchDocumentFailure{}}
	for _, id := range ids {
		node, ok := byID[id]
		if !ok || node.KBID != kbID {
			result.Failed = append(result.Failed, BatchDocumentFailure{ID: id, Reason: "内容不存在"})
			continue
		}
		selected[id] = true
	}
	order := batchDeleteOrder(ids, selected, children)
	locks := pgkb.New(tx)
	for _, id := range order {
		if _, err = locks.LockDocumentState(ctx, kbID, id); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				if selected[id] {
					result.Failed = append(result.Failed, BatchDocumentFailure{ID: id, Reason: "内容不存在"})
				}
				continue
			}
			return BatchDocumentResult{}, err
		}
		if err = queries.CancelKbLearningJobsByDocument(ctx, &id); err != nil {
			return BatchDocumentResult{}, err
		}
		if err = queries.DeleteKbChunksByDocument(ctx, id); err != nil {
			return BatchDocumentResult{}, err
		}
		deleted, err := queries.SoftDeleteKbDocument(ctx, id)
		if err != nil {
			return BatchDocumentResult{}, err
		}
		if deleted == 0 {
			if selected[id] {
				result.Failed = append(result.Failed, BatchDocumentFailure{ID: id, Reason: "内容不存在"})
			}
			continue
		}
		if err = recordContentChange(ctx, tx, actor, kbID, id, "delete"); err != nil {
			return BatchDocumentResult{}, err
		}
		if selected[id] {
			result.Succeeded = append(result.Succeeded, id)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return BatchDocumentResult{}, err
	}
	return result, nil
}

func batchDeleteOrder(ids []string, selected map[string]bool, children map[string][]string) []string {
	seen := map[string]bool{}
	var order []string
	var visit func(string)
	visit = func(id string) {
		if seen[id] {
			return
		}
		seen[id] = true
		for _, child := range children[id] {
			visit(child)
		}
		order = append(order, id)
	}
	for _, id := range ids {
		if selected[id] {
			visit(id)
		}
	}
	return order
}

func (s *Service) batchMoveDocuments(ctx context.Context, kbID string, ids []string, parentID *string, actor string, expected map[string]int64) (BatchDocumentResult, error) {
	tx, err := s.store.Pool.Begin(ctx)
	if err != nil {
		return BatchDocumentResult{}, err
	}
	defer rollback(ctx, tx, strings.Join(ids, ","))
	queries := pgkb.New(tx)
	book, err := pgkb.New(tx).LockResourceState(ctx, kbID)
	if err != nil {
		return BatchDocumentResult{}, err
	}
	if err = checkLockedWrite(ctx, tx, book.KnowledgeBase, actor); err != nil {
		return BatchDocumentResult{}, err
	}
	nodes, err := queries.DocumentStates(ctx, kbID)
	if err != nil {
		return BatchDocumentResult{}, err
	}
	byID := map[string]kbstore.DocumentState{}
	parents := map[string]string{}
	for _, node := range nodes {
		id := node.ID
		byID[id] = node
		parents[id] = deref(node.ParentID)
	}
	target, err := normalizeParentID(parentID)
	if err != nil {
		return BatchDocumentResult{}, err
	}
	if target != nil {
		parent, ok := byID[*target]
		if !ok || parent.KBID != kbID {
			return BatchDocumentResult{}, resource.Invalid("父节点不存在")
		}
		if parent.NodeType != "folder" {
			return BatchDocumentResult{}, resource.Invalid("只能放到文件夹下")
		}
	}
	for _, id := range ids {
		node, exists := byID[id]
		if !exists {
			if actor != "" {
				return BatchDocumentResult{}, resource.NotFound
			}
			continue
		}
		if err = requireDocumentVersion(ctx, tx, node, actor, expected[id]); err != nil {
			return BatchDocumentResult{}, err
		}
	}
	selected := map[string]bool{}
	result := BatchDocumentResult{Succeeded: []string{}, Failed: []BatchDocumentFailure{}}
	for _, id := range ids {
		node, ok := byID[id]
		if !ok || node.KBID != kbID {
			result.Failed = append(result.Failed, BatchDocumentFailure{ID: id, Reason: "内容不存在"})
			continue
		}
		if target != nil && (*target == id || documentDescendsFrom(parents, *target, id)) {
			result.Failed = append(result.Failed, BatchDocumentFailure{ID: id, Reason: "不能移动到自身或子节点下"})
			continue
		}
		selected[id] = true
	}
	moved := map[string]bool{}
	locks := pgkb.New(tx)
	for _, id := range ids {
		if !selected[id] || batchAncestorSelected(id, selected, parents) {
			continue
		}
		if _, err = locks.LockDocumentState(ctx, kbID, id); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				result.Failed = append(result.Failed, BatchDocumentFailure{ID: id, Reason: "内容不存在"})
				continue
			}
			return BatchDocumentResult{}, err
		}
		position, err := queries.NextKbDocumentPosition(ctx, kbstore.Siblings{KbID: kbID, ParentID: target})
		if err != nil {
			return BatchDocumentResult{}, err
		}
		if err = queries.MoveKbDocument(ctx, kbstore.Move{ID: id, ParentID: target, Position: position}); err != nil {
			return BatchDocumentResult{}, err
		}
		if err = bumpDocumentVersion(ctx, tx, byID[id]); err != nil {
			return BatchDocumentResult{}, err
		}
		if err = recordContentChange(ctx, tx, actor, kbID, id, "move"); err != nil {
			return BatchDocumentResult{}, err
		}
		result.Succeeded = append(result.Succeeded, id)
		moved[id] = true
	}
	// Selected descendants keep their parent and move with the selected ancestor.
	// Report them only after that ancestor has actually moved successfully.
	for _, id := range ids {
		if !selected[id] || !batchAncestorSelected(id, selected, parents) {
			continue
		}
		if batchAncestorSelected(id, moved, parents) {
			result.Succeeded = append(result.Succeeded, id)
		} else {
			result.Failed = append(result.Failed, BatchDocumentFailure{ID: id, Reason: "父文件夹移动失败"})
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return BatchDocumentResult{}, err
	}
	return result, nil
}

func batchAncestorSelected(id string, selected map[string]bool, parents map[string]string) bool {
	seen := map[string]bool{}
	for parent := parents[id]; parent != "" && !seen[parent]; parent = parents[parent] {
		if selected[parent] {
			return true
		}
		seen[parent] = true
	}
	return false
}
