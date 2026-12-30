package enginehost

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"net/http"
	"time"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/enginehost/sqlc"
	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
)

type Commands interface {
	ExchangeAt(context.Context, string, json.RawMessage, time.Time) (any, error)
}

func (s *Service) WithCommands(commands Commands) *Service { s.commands = commands; return s }

type hostRequest struct {
	HostID    string          `json:"host_id"`
	At        time.Time       `json:"at"`
	Payload   json.RawMessage `json:"payload"`
	Signature []byte          `json:"signature"`
}

func (s *Service) signedRequest(w http.ResponseWriter, r *http.Request, purpose string) *hostRequest {
	var in hostRequest
	if !decode(w, r, &in) {
		return nil
	}
	if !idPattern.MatchString(in.HostID) || !validReportTime(in.At, time.Now()) || len(in.Payload) > 32<<10 || !json.Valid(in.Payload) {
		fail(w, r, 400, "同步消息格式无效")
		return nil
	}
	q := sqlc.New(s.pool)
	public, err := q.HostKey(r.Context(), in.HostID)
	if err != nil {
		fail(w, r, 401, "宿主不可用")
		return nil
	}
	message := []byte("monkeyai-engine/" + purpose + "/v2\n" + s.server + "\n" + in.HostID + "\n" + in.At.UTC().Format(time.RFC3339Nano) + "\n" + hash(in.Payload))
	if len(public) != ed25519.PublicKeySize || !ed25519.Verify(public, message, in.Signature) {
		fail(w, r, 401, "宿主签名无效")
		return nil
	}
	return &in
}

func (s *Service) exchange(w http.ResponseWriter, r *http.Request) {
	in := s.signedRequest(w, r, "exchange")
	if in == nil {
		return
	}
	if s.commands == nil {
		fail(w, r, 503, "环境命令服务尚未配置")
		return
	}
	out, err := s.commands.ExchangeAt(r.Context(), in.HostID, in.Payload, in.At)
	if err != nil {
		fail(w, r, 409, "同步未接受，请保留本地结果并重试")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	resource.JSON(r.Context(), w, 200, out)
}

// exchange 的 acknowledged 只表示已收到报告，不证明后台采纳了对应代次。
func (s *Service) deletions(w http.ResponseWriter, r *http.Request) {
	in := s.signedRequest(w, r, "deletions")
	if in == nil {
		return
	}
	var ids []string
	if json.Unmarshal(in.Payload, &ids) != nil || len(ids) == 0 || len(ids) > 128 {
		fail(w, r, 400, "需指定 1 至 128 个环境")
		return
	}
	for _, id := range ids {
		if !idPattern.MatchString(id) {
			fail(w, r, 400, "环境 ID 无效")
			return
		}
	}
	rows, err := sqlc.New(s.pool).ConfirmedDeletions(r.Context(), sqlc.ConfirmedDeletionsParams{HostID: in.HostID, Ids: ids})
	if err != nil {
		fail(w, r, 500, "核对环境删除状态失败")
		return
	}
	confirmed := make(map[string]resource.Object, len(rows))
	for _, row := range rows {
		confirmed[row.ID] = resource.Object{"instance_id": row.InstanceID, "generation": row.Generation, "confirmed_at": row.DeletedAt.UTC()}
	}
	w.Header().Set("Cache-Control", "no-store")
	resource.JSON(r.Context(), w, 200, resource.Object{"confirmed": confirmed})
}
