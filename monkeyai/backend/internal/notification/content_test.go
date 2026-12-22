package notification

import (
	"errors"
	"strings"
	"testing"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/web"
)

func TestNotificationMarkdown(t *testing.T) {
	const base = "https://notify.example"
	for _, valid := range []string{
		"纯文本 **强调**", "![图片](https://notify.example/assets/image.png?a=1&b=2)",
		"![说明][logo]\n\n[logo]: https://NOTIFY.example:443/image.png",
		"示例：`<img src='demo'>`", "```markdown\n![](https://other.example/x)\n```",
		strings.Repeat("文", 5000),
	} {
		if err := validateBody(valid, base); err != nil {
			t.Errorf("valid Markdown rejected: %.60s: %v", valid, err)
		}
	}
	for _, body := range []string{
		"", "abc\x00", strings.Repeat("文", 5001), "<p>Hello</p>", "文字 <img src='https://notify.example/x'>",
		"![](http://notify.example/a)", "![](data:image/png;base64,AA==)", "![](//notify.example/a)",
		"![图](https://notify.example:8443/a)", "![](https://name:secret@notify.example/a)",
		"![图](https://notify.example.other.test/a)", "![](https://notify.example@other.test/a)",
		"![图片][x]\n\n[x]: https://other.test/a", "[![图片](https://other.test/a)](https://notify.example)",
	} {
		err := validateBody(body, base)
		if fail, ok := errors.AsType[*web.Error](err); !ok || fail.Status != 400 {
			t.Errorf("expected 400 for %.60s, got %v", body, err)
		}
	}
	for _, origin := range []string{"", "http://notify.example", "https://notify.example:8443"} {
		if err := validateBody("![](https://notify.example/a)", origin); err == nil {
			t.Errorf("allowed image for origin %q", origin)
		}
	}
}

func TestNotificationImageReferences(t *testing.T) {
	const base = "https://notify.example"
	const path = imagePrefix + "e8221eb9-95a8-48af-88ff-908b5014e016.png"
	for _, body := range []string{
		"![](" + base + path + ")",
		"![](https://NOTIFY.example" + path + ")",
		"![图][x]\n\n[x]: https://notify.example:443" + path,
	} {
		if err := validateBody(body, base); err != nil || !referencesImage(body, base, path) {
			t.Errorf("image mismatch: %s (%v)", body, err)
		}
	}
	for _, body := range []string{
		"![](https://other.example" + path + ")",
		"![](" + base + ":8443" + path + ")",
		"![](" + base + path + ".bak)",
		"~~~\n![](" + base + path + ")\n~~~",
	} {
		if referencesImage(body, base, path) {
			t.Errorf("unexpected image match: %s", body)
		}
	}
}

func TestNotificationValidationAndRetry(t *testing.T) {
	const a = "e8221eb9-95a8-48af-88ff-908b5014e016"
	const b = "eb5e26a8-f347-48c3-8204-e54dc1a25399"
	original := announcement{RequestID: " id ", Title: " 测试 ", Body: " **内容** ", UserIDs: []string{b, a, b}, GroupIDs: []string{a, b}}
	digest, err := original.normalize("")
	if err != nil || original.RequestID != "id" || original.Title != "测试" || original.Body != "**内容**" || len(digest) != 64 {
		t.Fatal(original, digest, err)
	}
	trial := announcement{RequestID: "id", Title: "测试", Body: "**内容**", UserIDs: []string{strings.ToUpper(a), b}, GroupIDs: []string{b, a, a}}
	if got, err := trial.normalize(""); err != nil || got != digest {
		t.Fatal(got, err)
	}
	trial.GroupIDs = []string{a}
	if got, err := trial.normalize(""); err != nil || got == digest {
		t.Fatal(got, err)
	}
	for _, title := range []string{"", "  ", strings.Repeat("字", 101)} {
		draft := original
		draft.Title = title
		if _, err := draft.normalize(""); err == nil {
			t.Fatal("invalid title accepted")
		}
	}
	title, body, err := FeedbackContent(new(" "+strings.Repeat("字", 100)), nil, "")
	if err != nil || title != strings.Repeat("字", 100) || body != "您提交的反馈已处理，感谢您的建议与支持。" {
		t.Fatal(title, body, err)
	}
	if _, _, err := FeedbackContent(nil, new("  "), ""); err == nil {
		t.Fatal("empty body accepted")
	}
}

func TestApprovalTextEscapesUserInput(t *testing.T) {
	title, body := approvalContent(Approval{Kind: "kb", Name: "![图](https://other.test/a)", Action: "permissions", Status: "rejected", Reason: "<b>改</b>\n# **后重试**"})
	if title != "您的申请已拒绝" || !strings.Contains(body, "知识库") || !strings.Contains(body, "修改权限") || !strings.Contains(body, "审核意见") || strings.Contains(body, "![") || strings.Contains(body, "<b>") || strings.Contains(body, "**") {
		t.Fatal(title, body)
	}
	if err := validateBody(body, ""); err != nil {
		t.Fatal(err)
	}
}
