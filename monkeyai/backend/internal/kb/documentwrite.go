package kb

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/identity"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/usecase"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/web"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
)

type updateInput struct {
	actor, id string
	changes   DocumentInput
}

type documentWrite struct {
	current kbstore.Document
	writer  kbstore.Writer
}

type updateHandler = usecase.Handler[updateInput, resource.Object]

func (p policy) updateCommand(authorize func(context.Context, kbstore.EditTx, updateInput) (documentWrite, error)) updateHandler {
	cmd := usecase.Command(p.store.WithinEdit, authorize, updateDocument,
		func(ctx context.Context, tx kbstore.EditTx, _ documentWrite) (kbstore.Document, error) {
			return tx.AuditUpdate(ctx)
		})
	return func(ctx context.Context, in updateInput) (resource.Object, error) {
		doc, err := cmd(ctx, in)
		if err != nil {
			return nil, documentError(ctx, resource.AsError(err))
		}
		return documentFields(doc), nil
	}
}

func authorizeMemberUpdate(ctx context.Context, tx kbstore.EditTx, in updateInput) (documentWrite, error) {
	if in.actor == "" {
		return documentWrite{}, resource.NotFound
	}
	return lockUpdate(ctx, tx, in, false)
}

func authorizeAdminUpdate(ctx context.Context, tx kbstore.EditTx, in updateInput) (documentWrite, error) {
	in.actor = adminID(ctx)
	if in.actor == "" || in.changes.KbID == "" {
		return documentWrite{}, resource.NotFound
	}
	return lockUpdate(ctx, tx, in, true)
}

// 仅兼容没有请求身份的进程内调用；HTTP、MCP 均不注册此入口。
func authorizeInternalUpdate(ctx context.Context, tx kbstore.EditTx, in updateInput) (documentWrite, error) {
	if _, ok := identity.UserFromContext(ctx); ok {
		return documentWrite{}, resource.NotFound
	}
	if _, ok := identity.PrincipalFromContext(ctx); ok {
		return documentWrite{}, resource.NotFound
	}
	return lockUpdate(ctx, tx, in, true)
}

func lockUpdate(ctx context.Context, tx kbstore.EditTx, in updateInput, admin bool) (documentWrite, error) {
	if in.id == "" {
		return documentWrite{}, resource.NotFound
	}
	k, role, err := tx.LockTarget(ctx, in.id, in.actor)
	if err != nil {
		return documentWrite{}, err
	}
	if id := in.changes.KbID; id != "" && strings.TrimSpace(id) != k.ID {
		return documentWrite{}, resource.NotFound
	}
	if admin {
		if in.actor != "" && role != "admin" {
			return documentWrite{}, resource.NotFound
		}
		if in.actor != "" && k.OwnershipType != "system" {
			return documentWrite{}, resource.Invalid("个人知识库在管理端仅支持读取")
		}
	} else {
		perm, err := contentPermissions(ctx, tx, k, in.actor, nil)
		if err != nil {
			return documentWrite{}, err
		}
		if !perm.CanRead {
			return documentWrite{}, resource.NotFound
		}
		if !perm.CanWriteContent {
			return documentWrite{}, web.Reject(http.StatusForbidden, "kb_write_forbidden", "知识库仅有只读权限")
		}
		if in.changes.ExpectedRevision == 0 && !(k.OwnershipType == "user" && k.OwnerUserID == in.actor) {
			return documentWrite{}, web.Reject(428, "precondition_required", "请先读取文档并提供 expected_revision")
		}
	}
	doc, writer, err := tx.LockDocument(ctx)
	if err != nil {
		return documentWrite{}, err
	}
	if doc.KBID != k.ID || doc.ID != in.id {
		return documentWrite{}, resource.NotFound
	}
	expected := in.changes.ExpectedRevision
	if err := checkRevision(int64(doc.Revision), expected); err != nil {
		return documentWrite{}, err
	}
	return documentWrite{doc, writer}, nil
}

func updateDocument(ctx context.Context, w documentWrite, in updateInput) error {
	d := w.current
	meta, content, err := documentChanges(d, in.changes)
	if err != nil {
		return err
	}
	changed := d.NodeType != "folder" && content != d.Content
	var n int64
	if changed {
		n, err = w.writer.UpdateBody(ctx, meta, content)
	} else {
		n, err = w.writer.UpdateMetadata(ctx, meta)
	}
	if err != nil {
		return err
	}
	if n == 0 {
		return revisionConflict()
	}
	if n != 1 {
		return errors.New("更新知识库文档影响行数异常")
	}
	if !changed && (d.NodeType == "folder" || d.Status != "pending" && d.Status != "learning") {
		return nil
	}
	if err = w.writer.CancelLearning(ctx); err != nil {
		return err
	}
	if changed {
		if err = w.writer.DeleteChunks(ctx); err != nil {
			return err
		}
	}
	return w.writer.EnqueueLearning(ctx)
}

func documentChanges(d kbstore.Document, in DocumentInput) (kbstore.Metadata, string, error) {
	m := kbstore.Metadata{Title: strings.TrimSpace(in.Title), SourceType: strings.TrimSpace(in.SourceType)}
	if m.Title == "" {
		m.Title = d.Title
	}
	if d.NodeType == "folder" {
		if in.edits != nil {
			return m, "", resource.Invalid("文件夹不支持正文编辑")
		}
		m.SourceType = "text"
		return m, "", nil
	}
	if m.SourceType == "" {
		m.SourceType = d.SourceType
	}
	if m.SourceType != "text" && m.SourceType != "file" && m.SourceType != "url" {
		return m, "", resource.Invalid("文档来源类型无效")
	}
	if d.SourceType == "file" && m.SourceType != "file" {
		return m, "", resource.Invalid("文件文档不支持改为文本文档，请重新上传文件")
	}
	value := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	if in.FileType != "" && in.FileType != value(d.FileType) {
		return m, "", resource.Invalid("file_type 不可修改")
	}
	if !textFileType(value(d.FileType)) && (in.edits != nil || in.ClearContent ||
		(in.Content != "" && in.Content != d.Content) || m.SourceType != d.SourceType ||
		(in.FileName != "" && in.FileName != value(d.FileName)) || (in.MimeType != "" && in.MimeType != value(d.MimeType))) {
		return m, "", resource.Invalid("此文档正文只读")
	}
	content := in.Content
	switch {
	case in.edits != nil:
		var err error
		content, err = applyTextEdits(d.Content, in.edits)
		if err != nil {
			return m, "", err
		}
	case in.ClearContent:
		content = ""
	case content == "":
		content = d.Content
	}
	if len(content) > importContentLimit || !utf8.ValidString(content) || strings.ContainsRune(content, 0) {
		return m, "", resource.Invalid("正文必须为 UTF-8 且不超过 16 MiB")
	}
	m.FileName = optionalString(strings.TrimSpace(in.FileName))
	m.MimeType = optionalString(strings.TrimSpace(in.MimeType))
	m.SizeBytes = int64(len(content))
	return m, content, nil
}
