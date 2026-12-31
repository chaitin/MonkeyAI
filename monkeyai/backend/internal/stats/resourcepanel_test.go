package stats

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http/httptest"
	"net/url"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/memberscope"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
)

const resourceLists = "/statistics/session-reporting/resources/"

func checkResourceLists(t *testing.T, s *Service, query string, rows []any) {
	t.Helper()
	want := make([]any, 0, len(rows))
	top := []any{}
	for _, raw := range rows {
		row := raw.(map[string]any)
		item := maps.Clone(row)
		delete(item, "available")
		delete(item, "adopted")
		want = append(want, item)
		if n, _ := row["uses"].(float64); n > 0 && row["key"] != "unattributed" && row["key"] != "unknown" {
			top = append(top, map[string]any{"key": row["key"], "name": row["name"], "source": row["source"], "uses": n})
		}
	}
	// 旧明细已按任务数降序、同分按键升序，稳定排序后即为原页面的前十名。
	sort.SliceStable(top, func(i, j int) bool {
		return top[i].(map[string]any)["uses"].(float64) > top[j].(map[string]any)["uses"].(float64)
	})
	for path, expected := range map[string][]any{"items": want, "ranking": top[:min(10, len(top))]} {
		out := request(t, s, resourceLists+path+"?"+query, 200)
		if !reflect.DeepEqual(out, resource.Object{"enabled": true, "items": expected}) {
			t.Fatalf("%s %s：得到 %v，期望 %v", path, query, out, expected)
		}
	}
}

func TestResourcePanelRanking(t *testing.T) {
	s, owner, _ := fixture(t)
	at := s.now().Add(-time.Hour)
	first, second := resource.ID(), resource.ID()
	for _, sid := range []string{first, second} {
		conversationSession(t, s, owner, sid, "排行", at)
		conversationTurn(t, s, sid, 1, at, "complete", nil, 0, 0)
	}
	const prefix = "00000000-0000-8000-8001-"
	exec(t, s, `INSERT INTO session_skill_events(session_id,turn_index,ordinal,skill_id,trigger,ok)
		SELECT $1,1,i,$2 || lpad(i::text,12,'0'),'model',true FROM generate_series(1,12) i`, first, prefix)
	// 12 号使用最多；11 和 10 号使用量相同，11 号涉及更多任务。未归属事件不参与排名。
	exec(t, s, `INSERT INTO session_skill_events(session_id,turn_index,ordinal,skill_id,trigger,ok) VALUES
		($1,1,13,$3,'user',true),($1,1,14,$3,'user',false),($1,1,15,$4,'user',true),($2,1,16,$5,'user',true),
		($1,1,17,'missing','user',false),($1,1,18,'missing','user',false)`,
		first, second, prefix+"000000000012", prefix+"000000000010", prefix+"000000000011")
	top := request(t, s, resourceLists+"ranking", 200)["items"].([]any)
	if len(top) != 10 {
		t.Fatal(top)
	}
	for i, n := range []int{12, 11, 10, 1, 2, 3, 4, 5, 6, 7} {
		if top[i].(map[string]any)["key"] != fmt.Sprintf("%s%012d", prefix, n) {
			t.Fatal("排行顺序错误", top)
		}
	}
	rows := request(t, s, resourceLists+"panel?block=items", 200)["items"].([]any)
	checkResourceLists(t, s, "kind=skill", rows)
	if len(rows) != 13 {
		t.Fatal("明细应保留榜外和未归属用量", rows)
	}
	for _, path := range []string{"ranking", "items"} {
		for _, query := range []string{"days=2", "kind=other", "block=items", "scope_group_id=bad"} {
			request(t, s, resourceLists+path+"?"+query, 400)
		}
		if rows := request(t, s, resourceLists+path+"?user=不存在", 200)["items"].([]any); len(rows) != 0 {
			t.Fatal("成员筛选未生效", rows)
		}
	}
}

func TestPanelSnapshotIsNotUsage(t *testing.T) {
	s, owner, _ := fixture(t)
	sid, rule, kb := resource.ID(), resource.ID(), resource.ID()
	at := s.now().Add(-time.Hour)
	conversationSession(t, s, owner, sid, "可用快照", at)
	conversationTurn(t, s, sid, 1, at, "complete", nil, 0, 0)
	conversationTurn(t, s, sid, 2, at.Add(time.Second), "complete", nil, 0, 0)
	exec(t, s, "INSERT INTO rules(id,name,content,ownership_type,owner_user_id) VALUES($1,'规则','内容','user',$2)", rule, owner)
	exec(t, s, "INSERT INTO knowledge_bases(id,name,ownership_type,owner_user_id,created_by_user_id) VALUES($1,'知识库','user',$2,$2)", kb, owner)
	for kind, id := range map[string]string{"rule": rule, "knowledge_base": kb, "expert": "monkeyai-design", "skill": "skill:expert:monkeyai-design:craft-color"} {
		namedSnapshot(t, s, sid, "snapshot", kind, id, nil, "可用资源")
		out := request(t, s, "/statistics/session-reporting/resources/panel?kind="+kind, 200)
		rows := out["items"].([]any)
		checkResourceLists(t, s, "kind="+kind, rows)
		if len(rows) != 1 || out["summary_observed"] != false || out["previous_summary"] != nil || len(out["trend"].([]any)) != 0 {
			t.Fatalf("%s 可用快照不能证明已使用：%v", kind, out)
		}
		row := rows[0].(map[string]any)
		number(t, row, "available", 1)
		if row["observed"] != false || row["adopted"] != nil {
			t.Fatal(row)
		}
		for _, key := range []string{"users", "tasks", "uses"} {
			if v, ok := row[key]; !ok || v != nil || out["summary"].(map[string]any)[key] != nil {
				t.Fatal(out)
			}
		}
	}
}

func TestResourcePanelHourlyWindow(t *testing.T) {
	s, user, _ := fixture(t)
	sid := resource.ID()
	now := s.now()
	conversationSession(t, s, user, sid, "小时窗口", now.Add(-48*time.Hour))
	for i, offset := range []time.Duration{-24*time.Hour - time.Second, -24 * time.Hour, -90 * time.Minute, -80 * time.Minute, -10 * time.Minute, 0} {
		conversationTurn(t, s, sid, i+1, now.Add(offset), "complete", nil, 0, 0)
	}
	expert := resource.ID()
	exec(t, s, "INSERT INTO experts(id,owner_user_id,created_by_user_id,name,description,prompt) VALUES($1,$2,$2,'专家','','测试')", expert, user)
	exec(t, s, "UPDATE sessions SET expert_id=$2 WHERE id=$1", sid, expert)
	namedSnapshot(t, s, sid, "snapshot", "expert", expert, nil, "专家")
	namedSnapshot(t, s, sid, "snapshot", "expert", "monkeyai-design", nil, "可用但未选择")
	out := request(t, s, "/statistics/session-reporting/resources/panel?kind=expert&days=1", 200)
	checkResourceLists(t, s, "kind=expert&days=1", out["items"].([]any))
	number(t, out["summary"].(map[string]any), "uses", 4)
	number(t, out["previous_summary"].(map[string]any), "uses", 1)
	trend := out["trend"].([]any)
	if len(trend) != 3 {
		t.Fatalf("期望三个有使用记录的小时，得到 %d", len(trend))
	}
	middle := trend[1].(map[string]any)
	number(t, middle, "uses", 2)
	if middle["day"] != now.Add(-90*time.Minute).In(time.FixedZone("上海", 8*3600)).Format("2006-01-02 15:00") {
		t.Fatal("趋势未按上海时间整点分组")
	}
	const builtin = "00000000-0000-8000-8000-000000000001"
	exec(t, s, "INSERT INTO experts(id,owner_user_id,created_by_user_id,name,description,prompt) VALUES($1,$2,$2,'内置','','测试')", builtin, user)
	exec(t, s, "UPDATE sessions SET expert_id=$2 WHERE id=$1", sid, builtin)
	namedSnapshot(t, s, sid, "snapshot", "expert", builtin, nil, "设计专家")
	top := request(t, s, resourceLists+"ranking?kind=expert&days=1", 200)["items"].([]any)
	if len(top) != 1 || top[0].(map[string]any)["source"] != "builtin" {
		t.Fatal(top)
	}
	number(t, top[0].(map[string]any), "uses", 4)
}

func TestPanelConnectorScopeAndRoot(t *testing.T) {
	s, user, _ := fixture(t)
	outside, connector, tool := resource.ID(), resource.ID(), resource.ID()
	exec(t, s, "INSERT INTO users(id,name,email) VALUES($1,'其他员工','another@invalid')", outside)
	exec(t, s, "INSERT INTO connectors(id,owner_user_id,name,url,authorization_mode) VALUES($1,$2,'连接器','https://example.com','none')", connector, user)
	exec(t, s, "INSERT INTO mcp_tools(id,connector_id,name,config_revision) VALUES($1,$2,'工具',1)", tool, connector)
	at := s.now().Add(-time.Hour)
	root, child, other := resource.ID(), resource.ID(), resource.ID()
	conversationSession(t, s, user, root, "主会话", at)
	conversationSession(t, s, user, child, "子会话", at)
	conversationSession(t, s, outside, other, "不可见会话", at)
	exec(t, s, "UPDATE sessions SET parent_session_id=$2 WHERE id=$1", child, root)
	for _, c := range []struct{ sid, owner, status string }{{root, user, "succeeded"}, {child, user, "failed"}, {other, outside, "succeeded"}} {
		exec(t, s, `INSERT INTO mcp_tool_calls(session_id,user_id,connector_id,tool_id,status,started_at,completed_at,duration_ms)
			VALUES($1,$2,$3,$4,$5,$6,$6,125)`, c.sid, c.owner, connector, tool, c.status, at)
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/statistics/session-reporting/resources/panel?kind=connector&resource="+connector, nil)
	s.resourcePanel(w, r, memberscope.Managed(user, []string{user}))
	var out resource.Object
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 {
		t.Fatal(w.Body.String(), err)
	}
	row := out["items"].([]any)[0].(map[string]any)
	number(t, row, "uses", 2)
	number(t, row, "users", 1)
	number(t, row, "tasks", 1)
	number(t, row, "failed", 1)
	number(t, row, "p95", 125)
	checkResourceLists(t, s, "kind=connector&user="+user, out["items"].([]any))
	number(t, out["tools"].([]any)[0].(map[string]any), "calls", 2)
}

func TestResourcePanelStrictAdoption(t *testing.T) {
	s, user, _ := fixture(t)
	path := "/statistics/session-reporting/resources/panel?kind=skill"
	const skill = "00000000-0000-8000-8001-000000000001"
	at := s.now().Add(-time.Hour)
	for i := 0; i < 2; i++ {
		sid := resource.ID()
		conversationSession(t, s, user, sid, "合成任务", at)
		conversationTurn(t, s, sid, 1, at, "complete", nil, 0, 0)
		conversationTurn(t, s, sid, 2, at.Add(time.Minute), "complete", nil, 0, 0)
		namedSnapshot(t, s, sid, "enabled", "skill", skill, nil, "技能")
		exec(t, s, "UPDATE session_turns SET resources_snapshot_id='enabled' WHERE session_id=$1 AND turn_index=1", sid)
		exec(t, s, "INSERT INTO session_skill_events(session_id,turn_index,ordinal,skill_id,trigger,ok) VALUES($1,$2,0,$3,'user',true)", sid, i+1, skill)
		out := request(t, s, path+"&block=items", 200)
		row := out["items"].([]any)[0].(map[string]any)
		number(t, row, "available", float64(i+1))
		number(t, row, "tasks", float64(i+1))
		if i == 0 {
			number(t, row, "adopted", 1)
		} else if row["adopted"] != nil {
			t.Fatal("不能用另一轮的调用推断同轮采用率", row)
		}
	}
	if len(request(t, s, path+"&user=不存在的成员", 200)["items"].([]any)) != 0 {
		t.Fatal("成员筛选未生效")
	}
}

func TestTurnContentSearchScope(t *testing.T) {
	s, owner, _ := fixture(t)
	outside := resource.ID()
	exec(t, s, "INSERT INTO users(id,name,email) VALUES($1,'其他员工','another@invalid')", outside)
	at := s.now().Add(-time.Hour)
	for _, uid := range []string{owner, outside} {
		sid := resource.ID()
		conversationSession(t, s, uid, sid, "测试任务", at)
		conversationTurn(t, s, sid, 1, at, "complete", "验收%_a", 0, 0)
		conversationTurn(t, s, sid, 2, at.Add(time.Second), "complete", "历史正文", 0, 0)
	}
	search := func(token string, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/statistics/conversations?content="+url.QueryEscape(token), nil)
		s.conversations(w, r, memberscope.Managed(owner, []string{owner}))
		var out struct {
			Items []struct {
				User string `json:"user_id"`
			} `json:"items"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 || len(out.Items) != want {
			t.Fatal("正文搜索范围错误", w.Code, err, len(out.Items))
		}
		for _, item := range out.Items {
			if item.User != owner {
				t.Fatal("正文命中跨越成员范围")
			}
		}
	}
	search("%_A", 1)
	search("不存在的内容", 0)
	search("历史正文", 1)
}

func TestResourcePanelWithoutBackfill(t *testing.T) {
	s, user, _ := fixture(t)
	at := s.now().Add(-time.Hour)
	sid := resource.ID()
	conversationSession(t, s, user, sid, "历史会话", at)
	conversationTurn(t, s, sid, 1, at, "complete", nil, 0, 0)
	const panel = "/statistics/session-reporting/resources/panel?kind="
	for _, kind := range []string{"expert", "rule", "knowledge_base"} {
		out := request(t, s, panel+kind, 200)
		if out["enabled"] != true || out["summary_observed"] != false || out["previous_summary"] != nil || len(out["items"].([]any)) != 0 {
			t.Fatalf("%s 没有采集依据，不应推断为实际使用或零基线：%v", kind, out)
		}
	}
}

func TestResourcePanelHistoricalSkillRebinding(t *testing.T) {
	s, user, _ := fixture(t)
	sid, expert, oldSkill, newSkill := resource.ID(), resource.ID(), resource.ID(), resource.ID()
	at := s.now().Add(-time.Hour)
	conversationSession(t, s, user, sid, "历史技能", at)
	conversationTurn(t, s, sid, 1, at, "complete", nil, 0, 0)
	exec(t, s, "INSERT INTO experts(id,ownership_type,owner_user_id,created_by_user_id,name,description,prompt) VALUES($1,'user',$2,$2,'专家','','测试')", expert, user)
	exec(t, s, `INSERT INTO skills(id,ownership_type,owner_user_id,name,description,package_file_name,package_s3_key,package_size_bytes,package_sha256)
		VALUES ($1,'user',$3,'同名技能','','','',0,''), ($2,'system',$3,'同名技能','','','',0,'')`, oldSkill, newSkill, user)
	exec(t, s, "INSERT INTO expert_skills(expert_id,skill_id) VALUES($1,$2)", expert, oldSkill)
	alias := "skill:expert:" + expert + ":同名技能"
	namedSnapshot(t, s, sid, "snapshot", "skill", strings.ToUpper(oldSkill), nil, "同名技能")
	namedSnapshot(t, s, sid, "snapshot", "skill", alias, nil, "同名技能")
	exec(t, s, `INSERT INTO session_skill_events(session_id,turn_index,ordinal,skill_id,trigger,ok)
		VALUES ($1,1,0,$2,'model',true),($1,1,1,$3,'model',false)`, sid, strings.ToUpper(oldSkill), alias)
	check := func() {
		t.Helper()
		out := request(t, s, "/statistics/session-reporting/resources/panel?kind=skill", 200)
		rows := out["items"].([]any)
		if len(rows) != 2 {
			t.Fatal(rows)
		}
		for _, v := range rows {
			r := v.(map[string]any)
			number(t, r, "uses", 1)
			switch r["key"] {
			case oldSkill:
				number(t, r, "failed", 0)
				number(t, r, "available", 1)
				number(t, r, "adopted", 1)
			case "unattributed":
				number(t, r, "failed", 1)
				number(t, r, "available", 0)
			default:
				t.Fatal("历史事件不应归到当前同名技能", r)
			}
		}
		number(t, out["summary"].(map[string]any), "uses", 2)
	}
	check()
	exec(t, s, "UPDATE expert_skills SET skill_id=$2 WHERE expert_id=$1", expert, newSkill)
	check()
}

func TestResourcePanelSkillEventsWithoutDoubleCounting(t *testing.T) {
	s, user, _ := fixture(t)
	const skill = "00000000-0000-8000-8001-000000000001"
	const panel = "/statistics/session-reporting/resources/panel?kind=skill"
	at := s.now().Add(-time.Hour)
	sid := resource.ID()
	conversationSession(t, s, user, sid, "混合上报", at)
	namedSnapshot(t, s, sid, "snapshot", "skill", skill, nil, "技能")
	namedSnapshot(t, s, sid, "snapshot", "skill", "skill:expert:monkeyai-design:craft-color", nil, "技能别名")
	for i, d := range []int{0, 0, -30} {
		conversationTurn(t, s, sid, i+1, at.AddDate(0, 0, d), "complete", nil, 0, 0)
	}
	exec(t, s, `INSERT INTO session_skill_events(session_id,turn_index,ordinal,skill_id,trigger,ok) VALUES
		($1,1,0,'skill:expert:monkeyai-design:craft-color','model',true),
		($1,1,1,'skill:expert:00000000-0000-8000-8000-000000000001:craft-color','model',false),
		($1,2,0,$2,'model',true),($1,3,0,$2,'model',true)`, sid, skill)
	exec(t, s, `INSERT INTO session_turn_tools(session_id,turn_index,ordinal,category,resource_id,calls,failed,duration_ms)
		VALUES($1,2,0,'skill',$2,1,0,1)`, sid, skill)
	out := request(t, s, panel+"&resource="+skill, 200)
	items := out["items"].([]any)
	checkResourceLists(t, s, "kind=skill", items)
	if part := request(t, s, panel+"&days=30&block=items", 200); !reflect.DeepEqual(part["items"], items) {
		t.Fatalf("技能明细与完整面板不一致：%v，期望 %v", part["items"], items)
	}
	if len(items) != 1 || items[0].(map[string]any)["key"] != skill {
		t.Fatal(items)
	}
	row := items[0].(map[string]any)
	if row["name"] != "craft-color" || row["source"] != "builtin" {
		t.Fatal("未从内置映射解析技能", row)
	}
	number(t, row, "failed", 1)
	number(t, row, "known", 3)
	number(t, row, "tasks", 1)
	number(t, row, "uses", 3)
	number(t, row, "available", 1)
	number(t, row, "adopted", 1)
	number(t, out["summary"].(map[string]any), "uses", 3)
	number(t, out["previous_summary"].(map[string]any), "uses", 1)
	number(t, out["trend"].([]any)[0].(map[string]any), "uses", 3)
	var n int
	if err := s.pool.QueryRow(t.Context(), "SELECT count(*) FROM session_skill_events WHERE session_id=$1", sid).Scan(&n); err != nil || n != 4 {
		t.Fatal("读取面板不应补写历史数据", n, err)
	}
}

func TestSkillPanelSharedSnapshot(t *testing.T) {
	s, user, _ := fixture(t)
	const skill = "00000000-0000-8000-8001-000000000001"
	const panel = "/statistics/session-reporting/resources/panel?kind=skill&days=30&block=items"
	at := s.now().Add(-time.Hour)
	root, child := resource.ID(), resource.ID()
	for _, sid := range []string{root, child} {
		conversationSession(t, s, user, sid, "共享快照", at)
		conversationTurn(t, s, sid, 1, at, "complete", nil, 0, 0)
	}
	exec(t, s, "UPDATE sessions SET parent_session_id=$2 WHERE id=$1", child, root)
	namedSnapshot(t, s, root, "snapshot", "skill", skill, nil, "技能")
	conversationTurn(t, s, root, 2, at.Add(time.Minute), "complete", nil, 0, 0)
	conversationTurn(t, s, root, 3, at.AddDate(0, 0, -30), "complete", nil, 0, 0)
	exec(t, s, `INSERT INTO session_skill_events(session_id,turn_index,ordinal,skill_id,trigger,ok) VALUES
		($1,1,0,$3,'user',true),($2,3,0,$3,'user',true)`, child, root, skill)
	row := request(t, s, panel, 200)["items"].([]any)[0].(map[string]any)
	number(t, row, "available", 1)
	number(t, row, "uses", 1)
	if row["adopted"] != nil {
		t.Fatal("不能用子会话或上个周期的事件证明本期采用", row)
	}
	exec(t, s, "INSERT INTO session_skill_events(session_id,turn_index,ordinal,skill_id,trigger,ok) VALUES($1,2,0,$2,'user',true)", root, skill)
	row = request(t, s, panel, 200)["items"].([]any)[0].(map[string]any)
	number(t, row, "available", 1)
	number(t, row, "adopted", 1)
	number(t, row, "uses", 2)
	number(t, row, "tasks", 1)
}

func TestResourceDetailsSharedSnapshot(t *testing.T) {
	s, user, _ := fixture(t)
	other, first, second, rule := resource.ID(), resource.ID(), resource.ID(), resource.ID()
	exec(t, s, "INSERT INTO users(id,name,email) VALUES($1,'其他成员','other@invalid')", other)
	exec(t, s, "INSERT INTO rules(id,name,content,ownership_type,owner_user_id) VALUES($1,'规则','内容','user',$2)", rule, user)
	const snapshot = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	at := s.now().Add(-time.Hour)
	for sid, uid := range map[string]string{first: user, second: other} {
		conversationSession(t, s, uid, sid, "共享快照", at)
		conversationTurn(t, s, sid, 1, at, "complete", nil, 0, 0)
		namedSnapshot(t, s, sid, snapshot, "rule", rule, nil, "规则")
		exec(t, s, "UPDATE session_turns SET resources_snapshot_id=$2 WHERE session_id=$1", sid, snapshot)
	}
	exec(t, s, "INSERT INTO session_resource_usages(session_id,turn_index,kind,use_count) VALUES($1,1,'rule',0)", first)
	const path = resourceLists + "items?kind=rule&days=30"
	rows := request(t, s, path, 200)["items"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["uses"] != nil {
		t.Fatal("只有部分会话覆盖，不能按零次统计", rows)
	}
	rows = request(t, s, path+"&user="+user, 200)["items"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["uses"] != float64(0) {
		t.Fatal("筛选外的会话不应影响覆盖判断", rows)
	}
	exec(t, s, `INSERT INTO session_resource_usages(session_id,turn_index,kind,resource_id,use_count) VALUES
		($1,1,'rule',$3,1),($2,1,'rule',$3,1)`, first, second, rule)
	row := request(t, s, path, 200)["items"].([]any)[0].(map[string]any)
	for _, key := range []string{"users", "tasks", "uses"} {
		number(t, row, key, 2)
	}
}

func TestResourcePanelReportedUsage(t *testing.T) {
	s, user, _ := fixture(t)
	root, child, rule, kb := resource.ID(), resource.ID(), resource.ID(), resource.ID()
	exec(t, s, "INSERT INTO rules(id,name,content,ownership_type,owner_user_id) VALUES($1,'规则','内容','user',$2)", rule, user)
	exec(t, s, "INSERT INTO knowledge_bases(id,name,ownership_type,owner_user_id,created_by_user_id) VALUES($1,'知识库','user',$2,$2)", kb, user)
	at := s.now().Add(-time.Hour)
	for _, sid := range []string{root, child} {
		conversationSession(t, s, user, sid, "资源使用", at)
		conversationTurn(t, s, sid, 1, at, "complete", nil, 0, 0)
		namedSnapshot(t, s, sid, "snapshot", "rule", rule, nil, "规则")
		namedSnapshot(t, s, sid, "snapshot", "knowledge_base", kb, nil, "知识库")
	}
	exec(t, s, "UPDATE sessions SET parent_session_id=$2 WHERE id=$1", child, root)
	conversationTurn(t, s, root, 2, at.AddDate(0, 0, -30), "complete", nil, 0, 0)
	exec(t, s, `INSERT INTO session_resource_usages(session_id,turn_index,kind,use_count) VALUES
		($1,1,'rule',0),($2,1,'rule',0),($1,2,'knowledge_base',0)`, root, child)
	const panel = "/statistics/session-reporting/resources/panel?days=30&kind="
	zero := request(t, s, panel+"rule", 200)
	checkResourceLists(t, s, "kind=rule", zero["items"].([]any))
	if zero["summary_observed"] != true || zero["previous_summary"] != nil || zero["usage_from"] != nil || zero["coverage_from"] == nil {
		t.Fatal(zero)
	}
	if len(zero["items"].([]any)) != 1 {
		t.Fatal("采集标记不能产生额外的资源明细", zero["items"])
	}
	row := zero["items"].([]any)[0].(map[string]any)
	if row["observed"] != true {
		t.Fatal(row)
	}
	for _, key := range []string{"users", "tasks", "uses"} {
		number(t, zero["summary"].(map[string]any), key, 0)
		number(t, zero["trend"].([]any)[0].(map[string]any), key, 0)
		number(t, row, key, 0)
	}
	number(t, row, "adopted", 0)
	exec(t, s, "UPDATE session_turns SET truncated=true WHERE session_id=$1", child)
	partial := request(t, s, panel+"rule", 200)
	checkResourceLists(t, s, "kind=rule", partial["items"].([]any))
	if partial["summary_observed"] != false || partial["items"].([]any)[0].(map[string]any)["uses"] != nil {
		t.Fatal("截断的轮次不能推断零用量", partial)
	}
	unknown := request(t, s, panel+"knowledge_base", 200)
	if unknown["summary_observed"] != false || unknown["items"].([]any)[0].(map[string]any)["observed"] != false {
		t.Fatal(unknown)
	}
	number(t, unknown["previous_summary"].(map[string]any), "uses", 0)
	exec(t, s, `INSERT INTO session_resource_usages(session_id,turn_index,kind,resource_id,use_count) VALUES
		($1,1,'rule',$3,1),($2,1,'rule',$3,1),($1,1,'knowledge_base',$4,3),($2,1,'knowledge_base',$4,2)`, root, child, rule, kb)
	for _, tc := range []struct {
		kind, id string
		uses     float64
	}{{"rule", rule, 2}, {"knowledge_base", kb, 5}} {
		path := panel + tc.kind + "&resource=" + tc.id
		out := request(t, s, path+"&block=activity", 200)
		items := request(t, s, path+"&block=items", 200)["items"].([]any)
		checkResourceLists(t, s, "kind="+tc.kind, items)
		row := items[0].(map[string]any)
		if len(items) != 1 || row["key"] != tc.id || row["observed"] != true || out["usage_from"] == nil {
			t.Fatal(out, items)
		}
		for _, counts := range []map[string]any{out["summary"].(map[string]any), out["trend"].([]any)[0].(map[string]any), row} {
			number(t, counts, "users", 1)
			number(t, counts, "tasks", 1)
			number(t, counts, "uses", tc.uses)
		}
		number(t, row, "adopted", 1)
		number(t, out["summary"].(map[string]any), "resources", 1)
		if hidden := request(t, s, path+"&user=不可见", 200); hidden["summary_observed"] != false || len(hidden["items"].([]any)) != 0 {
			t.Fatal(hidden)
		}
	}
}
