package notification

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/notification/sqlc"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/web"
	"github.com/jackc/pgx/v5"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
)

var markdown = goldmark.New(goldmark.WithExtensions(extension.GFM))

func validateTitle(title string) error {
	if title == "" || utf8.RuneCountInString(title) > 100 || strings.ContainsRune(title, 0) {
		return web.BadRequest("notification_title")
	}
	return nil
}

func validateBody(body, publicURL string) error {
	if body == "" || utf8.RuneCountInString(body) > 5000 || strings.ContainsRune(body, 0) {
		return web.BadRequest("notification_body")
	}
	doc := markdown.Parser().Parse(text.NewReader([]byte(body)))
	return ast.Walk(doc, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := node.(type) {
		case *ast.HTMLBlock, *ast.RawHTML:
			return ast.WalkStop, web.BadRequest("notification_html")
		case *ast.Image:
			if _, err := imagePath(string(n.Destination), publicURL); err != nil {
				return ast.WalkStop, err
			}
		}
		return ast.WalkContinue, nil
	})
}

func imagePath(raw, publicURL string) (string, error) {
	invalid := web.BadRequest("notification_image")
	origin, err := url.Parse(publicURL)
	if err != nil {
		return "", invalid.WithCause(err)
	}
	image, err := url.Parse(raw)
	if err != nil {
		return "", invalid.WithCause(err)
	}
	if origin.Scheme != "https" || image.Scheme != "https" || image.User != nil ||
		image.Hostname() == "" || !strings.EqualFold(origin.Hostname(), image.Hostname()) ||
		cmp.Or(image.Port(), "443") != cmp.Or(origin.Port(), "443") ||
		strings.ContainsAny(raw, " \t\n\r\\") {
		return "", invalid
	}
	return image.Path, nil
}

// Match actual Markdown images, including references, not examples in code blocks.
func referencesImage(body, publicURL, path string) bool {
	doc := markdown.Parser().Parse(text.NewReader([]byte(body)))
	found := false
	_ = ast.Walk(doc, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if img, ok := node.(*ast.Image); entering && ok {
			if p, err := imagePath(string(img.Destination), publicURL); err == nil && p == path {
				found = true
				return ast.WalkStop, nil
			}
		}
		return ast.WalkContinue, nil
	})
	return found
}

// FeedbackContent preserves omitted fields for clients that only submit a state.
func FeedbackContent(title, body *string, publicURL string) (string, string, error) {
	subject, content := "您的反馈已处理", "您提交的反馈已处理，感谢您的建议与支持。"
	if title != nil {
		subject = strings.TrimSpace(*title)
	}
	if body != nil {
		content = strings.TrimSpace(*body)
	}
	if err := validateTitle(subject); err != nil {
		return "", "", err
	}
	return subject, content, validateBody(content, publicURL)
}

func NotifyFeedback(ctx context.Context, tx pgx.Tx, id, actorID, userID, title, body string) error {
	return sqlc.New(tx).Notify(ctx, sqlc.NotifyParams{
		Kind: "feedback", SourceID: id, ActorID: actorID, UserID: userID, Title: title, Body: body,
	})
}

// Approval contains only fields visible to the applicant, never a resource draft.
type Approval struct {
	ID, ActorID, RequesterID, Kind, Name, Action, Status, Reason string
}

func NotifyApproval(ctx context.Context, tx pgx.Tx, event Approval) error {
	title, body := approvalContent(event)
	if err := validateBody(body, ""); err != nil {
		return err
	}
	return sqlc.New(tx).Notify(ctx, sqlc.NotifyParams{
		Kind: "approval", SourceID: event.ID, ActorID: event.ActorID, UserID: event.RequesterID, Title: title, Body: body,
	})
}

func approvalContent(event Approval) (string, string) {
	kind := map[string]string{"model": "大模型", "kb": "知识库", "rule": "规则", "skill": "技能", "expert": "专家", "connector": "连接器"}[event.Kind]
	action := map[string]string{"create": "创建", "update": "修改", "share": "分享", "permissions": "修改权限"}[event.Action]
	result := map[string]string{"approved": "已通过", "rejected": "已拒绝"}[event.Status]
	body := fmt.Sprintf("资源类型：%s\n\n资源名称：%s\n\n申请动作：%s\n\n审核结果：%s", kind, escapeText(event.Name), action, result)
	if reason := strings.TrimSpace(event.Reason); reason != "" {
		body += "\n\n审核意见：" + escapeText(reason)
	}
	return "您的申请" + result, body
}

// Keep each value inline and escape Markdown punctuation including entity delimiters.
func escapeText(value string) string {
	var out strings.Builder
	for _, r := range strings.TrimSpace(value) {
		switch {
		case r == '\n' || r == '\r':
			r = ' '
		case r >= '!' && r <= '/' || r >= ':' && r <= '@' || r >= '[' && r <= 96 || r >= '{' && r <= '~':
			out.WriteByte('\\')
		}
		out.WriteRune(r)
	}
	return out.String()
}
