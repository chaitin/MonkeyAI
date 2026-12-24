package billing

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/billing/sqlc"
)

var ErrASRBusy = errors.New("用户已有录音会话")

func (s *Service) PrepareASR(ctx context.Context, id string, n int64, reason, task string, duration *int64) error {
	rows, err := sqlc.New(s.pool).PrepareASR(ctx, sqlc.PrepareASRParams{ID: id, InputPcmBytes: n, Reason: reason, ProviderTaskID: task, ProviderAudioMs: duration})
	if err != nil {
		return err
	}
	if rows != 1 {
		return errors.New("识别会话已结束")
	}
	return nil
}

// 先持久化交付结果；结算中断后只按该记录恢复，不依据上游状态推断交付。
func (s *Service) EndASR(ctx context.Context, id, status, code string, nonempty bool) error {
	if status != "written" && status != "failed" && status != "cancelled" {
		return errors.New("识别结果状态无效")
	}
	n, err := sqlc.New(s.pool).EndASR(ctx, sqlc.EndASRParams{ID: id, Outcome: status, Code: code, Charge: status == "written" && nonempty})
	if err != nil || n == 0 {
		return err
	}
	return s.Finish(ctx, id, Usage{Known: true, Result: "failed"})
}

func (s *Service) WithAudioCleanup(remove func(context.Context, string, string) error) *Service {
	s.deleteAudio = remove
	return s
}
func (s *Service) TrackAudio(ctx context.Context, id, proxyID string) error {
	n, err := sqlc.New(s.pool).TrackAudio(ctx, sqlc.TrackAudioParams{ID: id, StorageProxy: proxyID})
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("无法登记录音清理任务")
	}
	return nil
}
func (s *Service) ClearAudio(ctx context.Context, id string) error {
	return sqlc.New(s.pool).ClearAudio(ctx, id)
}
func (s *Service) SaveAudioTask(ctx context.Context, id, task string) error {
	return sqlc.New(s.pool).SaveAudioTask(ctx, sqlc.SaveAudioTaskParams{ID: id, ProviderTaskID: task})
}

func (s *Service) recoverASR(ctx context.Context) error {
	q := sqlc.New(s.pool)
	if err := q.ExpireASR(ctx); err != nil {
		return err
	}
	ids, err := q.PendingASR(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		child, cancel := context.WithTimeout(ctx, 30*time.Second)
		err = s.Finish(child, id, Usage{Known: true, Result: "failed"})
		cancel()
		if err != nil {
			slog.With("error", err, "transaction_id", id).WarnContext(ctx, "恢复语音计费失败")
		}
	}
	if s.deleteAudio != nil {
		pending, e := q.ClaimAudio(ctx)
		if e != nil {
			return e
		}
		for _, job := range pending {
			c, stop := context.WithTimeout(ctx, 5*time.Second)
			e = s.deleteAudio(c, job.StorageProxy, job.ID)
			if e == nil {
				e = q.ClearAudio(c, job.ID)
			}
			stop()
			if e != nil {
				slog.With("transaction_id", job.ID).WarnContext(ctx, "清理语音对象失败，将重试")
			}
		}
	}
	return nil
}

func asrUsage(row sqlc.GetASRUsageRow) (Usage, error) {
	u := Usage{Known: true, ErrorCode: row.ErrorCode, RequestID: row.ProviderTaskID, InputAudioMs: row.InputPcmBytes / 32}
	switch row.Status {
	case "written":
		u.Result = "succeeded"
		u.AudioMs = row.AudioMs
	case "cancelled", "failed":
		u.Result = row.Status
	default:
		return Usage{}, errors.New("不能结算尚未终止的语音会话")
	}
	return u, nil
}
