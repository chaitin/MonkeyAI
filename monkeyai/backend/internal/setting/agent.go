package setting

import (
	"context"
	"net/http"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/internal/web"
	"github.com/go-chi/chi/v5"
)

func (s *Service) RegisterAgent(router chi.Router) {
	web.Routes(router).Get("/settings", func(ctx context.Context) (map[string]any, error) {
		config, err := s.AgentConfig(ctx)
		if err != nil {
			return nil, web.Reject(http.StatusInternalServerError, "setting_error", "读取设置失败").WithCause(err)
		}
		return map[string]any{"settings": config.Settings}, nil
	}, web.WithETag())
}
