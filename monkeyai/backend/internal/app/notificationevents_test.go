package app

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/feedback"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/identity"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/memberscope"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/rule"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/setting"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/logging"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

func TestNotificationBusinessEvents(t *testing.T) {
	ctx := t.Context()
	pool := designAppDatabase(t)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	count := func(want int, query string, args ...any) {
		t.Helper()
		var got int
		if err := pool.QueryRow(ctx, query, args...).Scan(&got); err != nil || got != want {
			t.Fatalf("%s: got %d, want %d: %v", query, got, want, err)
		}
	}

	admin, author := resource.ID(), resource.ID()
	exec(`INSERT INTO users(id,name,email,role) VALUES
	    ($1,'审核员','reviewer@example.test','admin'), ($2,'提交者','author@example.test','user')`, admin, author)
	const cookie = "test-notification-secret"
	exec(`INSERT INTO browser_sessions(user_id,token_hash,authentication_method,expires_at)
	    VALUES($1,$2,'password',now()+interval '1 hour')`, admin, fmt.Sprintf("%x", sha256.Sum256([]byte(cookie))))
	var logs bytes.Buffer
	router := chi.NewRouter()
	router.Use(logging.HTTP(logging.New(&logs, slog.LevelWarn)), identity.NewService(pool, nil, "").RequireAdmin)
	store := resource.NewStore(pool)
	rules := rule.NewService(store)
	store.RegisterReviews(router, chi.NewRouter(), map[string]resource.Publish{"rule": rules.PublishDraft})
	feedback.NewService(pool, nil).WithPublicURL("https://admin.example.test").RegisterAdmin(router, memberscope.AdminOnly(router.Get))
	request := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: "monkeyai_session", Value: cookie})
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	expect := func(method, path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		res := request(method, path, body)
		if res.Code != status {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, res.Code, status, res.Body)
		}
		return res
	}
	draft := func(id string) string {
		t.Helper()
		var receipt resource.Object
		input := resource.Object{"name": "测试规则", "content": "不应复制的草稿"}
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			var err error
			receipt, err = resource.QueueDraft(ctx, tx, author, "rule", id, "create", resource.SafeDraft(input), input)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return receipt.String("approval_id")
	}

	// Neither automatic approval, share withdrawal nor clearing a pending draft is a manual decision.
	kinds := map[string]resource.Shareable{"rule": rules}
	share := resource.ShareInput{Resources: []resource.ShareResource{{Type: "rule", ID: resource.ID()}}, UserIDs: []string{admin}}
	draft(share.Resources[0].ID)
	if err := store.Share(ctx, author, share, false, kinds); err != nil {
		t.Fatal(err)
	}
	count(1, "SELECT count(*) FROM approval_requests WHERE action='share' AND status='approved' AND reviewer_id IS NULL")
	if _, err := setting.NewPostgres(pool).PatchMemberPolicy(ctx, "rule", "share", "approval", admin); err != nil {
		t.Fatal(err)
	}
	share.Resources[0].ID = resource.ID()
	draft(share.Resources[0].ID)
	for _, revoke := range []bool{false, true} {
		if err := store.Share(ctx, author, share, revoke, kinds); err != nil {
			t.Fatal(err)
		}
	}
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		return resource.ClearDraft(ctx, tx, author, "rule", share.Resources[0].ID)
	}); err != nil {
		t.Fatal(err)
	}
	count(2, "SELECT count(*) FROM approval_requests WHERE status='rejected' AND reviewer_id IS NULL")
	count(0, "SELECT count(*) FROM notifications")

	id, feedbackID := resource.ID(), resource.ID()
	approvalID := draft(id)
	approvalPath := "/approvals/" + approvalID + "/decision"
	feedbackPath := "/feedback/" + feedbackID
	exec(`INSERT INTO feedbacks(id,user_id,category,content,platform,state,request_hash)
	    VALUES($1,$2,'bug','不应复制的反馈','web','new','hash')`, feedbackID, author)

	// A recipient failure must roll back the message, business status, and draft publication.
	exec(`CREATE FUNCTION fail_recipient() RETURNS trigger LANGUAGE plpgsql AS $$
	    BEGIN RAISE EXCEPTION 'notification recipient unavailable'; END $$;
	    CREATE TRIGGER fail_recipient BEFORE INSERT ON notification_recipients
	    FOR EACH ROW EXECUTE FUNCTION fail_recipient();`)
	for _, res := range []*httptest.ResponseRecorder{
		expect("POST", approvalPath, `{"status":"approved"}`, 500),
		expect("PATCH", feedbackPath, `{"state":"resolved"}`, 500),
	} {
		requestID := res.Header().Get("X-Request-ID")
		found := false
		for line := range strings.Lines(logs.String()) {
			if strings.Contains(line, requestID) && strings.Contains(line, "notification recipient unavailable") {
				found = true
			}
		}
		if requestID == "" || !found || strings.Contains(logs.String(), cookie) || strings.Contains(res.Body.String(), "recipient unavailable") {
			t.Fatalf("unexpected error response or logs: %s %s", res.Body, logs.String())
		}
	}
	exec("DROP TRIGGER fail_recipient ON notification_recipients")
	count(0, "SELECT count(*) FROM notifications")
	count(0, "SELECT count(*) FROM rules WHERE id=$1", id)
	count(1, "SELECT count(*) FROM approval_requests WHERE id=$1 AND status='pending'", approvalID)
	count(1, "SELECT count(*) FROM feedbacks WHERE id=$1 AND state='new'", feedbackID)

	// An unpublished resource has only an ID in its share summary.
	share.Resources[0].ID = id
	if err := store.Share(ctx, author, share, false, kinds); err != nil {
		t.Fatal(err)
	}
	var shareID string
	if err := pool.QueryRow(ctx, "SELECT id FROM approval_requests WHERE resource_id=$1 AND action='share'", id).Scan(&shareID); err != nil {
		t.Fatal(err)
	}
	expect("POST", "/approvals/"+shareID+"/decision", `{"status":"rejected","reason":"需调整范围"}`, 200)
	expect("POST", approvalPath, `{"status":"approved"}`, 200)
	expect("POST", approvalPath, `{"status":"rejected"}`, 409)
	count(1, "SELECT count(*) FROM rules WHERE id=$1", id)
	count(1, `SELECT count(*) FROM notifications WHERE kind='approval' AND source_id=$1
	    AND content LIKE '%测试规则%分享%拒绝%需调整范围%'`, shareID)
	count(1, `SELECT count(*) FROM notifications WHERE kind='approval' AND source_id=$1
	    AND content LIKE '%测试规则%创建%通过%' AND content NOT LIKE '%审核意见%'`, approvalID)

	// A legacy pending share can outlive the draft. Rejection must still succeed.
	orphanID, missingID := resource.ID(), resource.ID()
	exec(`INSERT INTO approval_requests(id,requester_id,action,resource_type,resource_id,summary)
	    VALUES ($1,$2,'share','rule',$3,jsonb_build_object('name',$3::uuid))`, orphanID, author, missingID)
	expect("POST", "/approvals/"+orphanID+"/decision", `{"status":"rejected"}`, 200)
	count(1, `SELECT count(*) FROM notifications WHERE source_id=$1
	    AND strpos(replace(content, '\', ''), $2) > 0`, orphanID, missingID)

	for _, invalid := range []string{
		`{"state":"ignored","notification_title":"无效"}`,
		`{"state":"new","notification_body":"无效"}`,
		`{"state":"new","notification_body":null}`,
		`{"state":"resolved","notification_title":null}`,
		`{"state":"resolved","notification_title":" "}`,
		`{"state":"resolved","notification_body":"![](https://unknown.example.test/i.png)"}`,
	} {
		expect("PATCH", feedbackPath, invalid, 400)
	}
	expect("PATCH", feedbackPath, `{"state":"ignored"}`, 200)
	expect("PATCH", feedbackPath, `{"state":"new"}`, 200)
	count(0, "SELECT count(*) FROM notifications WHERE kind='feedback'")
	results := make(chan *httptest.ResponseRecorder, 6)
	for range cap(results) {
		go func() { results <- request("PATCH", feedbackPath, `{"state":"resolved"}`) }()
	}
	for range cap(results) {
		if res := <-results; res.Code != 200 || !strings.Contains(res.Body.String(), `"state":"resolved"`) {
			t.Fatalf("resolve feedback: %d %s", res.Code, res.Body)
		}
	}
	count(1, "SELECT count(*) FROM notifications WHERE kind='feedback' AND source_id=$1 AND title='您的反馈已处理'", feedbackID)
	expect("PATCH", feedbackPath, `{"state":"ignored"}`, 200)
	expect("PATCH", feedbackPath, `{"state":"resolved","notification_title":"  已修复  ","notification_body":" ![结果](https://admin.example.test/i.png) "}`, 200)
	expect("PATCH", feedbackPath, `{"state":"resolved"}`, 200)
	count(1, `SELECT count(*) FROM notifications WHERE kind='feedback' AND source_id=$1 AND title='已修复'
	    AND content='![结果](https://admin.example.test/i.png)'`, feedbackID)
	count(5, "SELECT count(*) FROM notifications")
	count(5, "SELECT count(*) FROM notification_recipients")
	count(5, `SELECT count(*) FROM notifications n JOIN notification_recipients r ON r.notification_id=n.id
	    WHERE n.actor_id=$1 AND r.user_id=$2 AND r.read_at IS NULL AND n.content NOT LIKE '%不应复制%'`, admin, author)
}
