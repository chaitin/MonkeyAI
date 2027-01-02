package standalone

import (
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"regexp"
	"slices"
	"time"

	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/lifecycle"
)

type Files struct{ Binary, Engine, Version string }

const Binary = "/opt/monkeyai/monkeyai-runtime"
const Engine = "/opt/monkeyai/ohmyagent"
const StateDir = "/var/lib/monkeyai/state"

var machineID = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$`)

type Request struct {
	EnvironmentID string `json:"environment_id"`
	InstanceID    string `json:"instance_id"`
	Generation    int64  `json:"generation"`
	MachineID     string `json:"machine_id"`
	PublicKey     string `json:"public_key"`
	UserCode      string `json:"user_code,omitempty"`
}
type Reply struct {
	Request Request `json:"request"`
	Reason  string  `json:"reason"`
}
type Approve func(context.Context, Request) error

type Status struct {
	MachineID  string   `json:"machineId"`
	PublicKey  string   `json:"publicKey"`
	Authorized bool     `json:"authorized"`
	Account    *Account `json:"account"`
}
type Account struct {
	Server   string `json:"serverUrl"`
	ServerID string `json:"serverId"`
	UserID   string `json:"userId"`
}

func (s Status) Valid() bool {
	public, err := base64.RawURLEncoding.Strict().DecodeString(s.PublicKey)
	return err == nil && len(public) == 32 && machineID.MatchString(s.MachineID)
}
func (s Status) matches(r *lifecycle.Runtime) bool {
	return s.Valid() && s.Authorized && s.Account != nil && s.Account.Server == r.Server && s.Account.ServerID == r.ServerID && s.Account.UserID == r.UserID
}

type Runner interface {
	Status(context.Context, lifecycle.Spec) (Status, error)
	Login(context.Context, lifecycle.Spec, lifecycle.Runtime, func(string) error) error
	Serve(context.Context, lifecycle.Spec, bool) error
}

type Route struct {
	URL      string
	Previous []string
}

func Ensure(ctx context.Context, s lifecycle.Spec, runner Runner, approve Approve, observe bool) error {
	return (Route{}).Ensure(ctx, s, runner, approve, observe)
}

func (route Route) Ensure(ctx context.Context, s lifecycle.Spec, runner Runner, approve Approve, observe bool) error {
	if s.Runtime == nil {
		return nil
	}
	if err := s.Validate(); err != nil {
		return err
	}
	if approve == nil {
		return errors.New("缺少后台运行时授权入口")
	}
	status, err := runner.Status(ctx, s)
	if err != nil {
		return err
	}
	// 访问地址只用于登录，绝不改动用于核验容器、实例盘和进程的规格。
	target := *s.Runtime
	switched := len(route.Previous) > 0 && (target.Server == route.URL || slices.Contains(route.Previous, target.Server))
	if switched {
		target.Server = route.URL
	}
	prior := status
	request := func(status Status, code string) error {
		if switched && prior.Valid() && (status.MachineID != prior.MachineID || status.PublicKey != prior.PublicKey) {
			return errors.New("切换访问地址时设备身份发生变化，拒绝授权")
		}
		if !status.Valid() {
			return errors.New("运行时公开身份无效")
		}
		started := time.Now()
		err := approve(ctx, Request{EnvironmentID: s.EnvironmentID, InstanceID: s.InstanceID, Generation: s.Generation, MachineID: status.MachineID, PublicKey: status.PublicKey, UserCode: code})
		if !observe && err == nil {
			slog.InfoContext(ctx, "后台已确认 runtime 授权", "environment_id", s.EnvironmentID, "generation", s.Generation, "device_login", code != "", "elapsed", time.Since(started))
		}
		return err
	}
	if !status.matches(&target) {
		if observe {
			return errors.New("运行时授权已丢失，不自动登录")
		}
		if a := status.Account; a != nil {
			known := a.Server == target.Server || switched && status.Valid() && slices.Contains(route.Previous, a.Server)
			if !known || a.UserID != target.UserID || a.ServerID != target.ServerID {
				return errors.New("持久目录已属于其他账号或后台")
			}
		}
		slog.Info("开始 runtime 设备登录", "environment_id", s.EnvironmentID, "generation", s.Generation)
		if err := runner.Login(ctx, s, target, func(code string) error {
			current, err := runner.Status(ctx, s)
			if err != nil {
				return err
			}
			slog.Info("等待后台批准设备授权", "environment_id", s.EnvironmentID, "generation", s.Generation)
			return request(current, code)
		}); err != nil {
			return err
		}
		status, err = runner.Status(ctx, s)
		if err != nil {
			return err
		}
		if !status.matches(&target) {
			return errors.New("运行时登录未确认预期身份")
		}
	}
	if err := request(status, ""); err != nil {
		return err
	}
	if !observe {
		slog.Info("启动 runtime 服务", "environment_id", s.EnvironmentID, "generation", s.Generation)
	}
	return runner.Serve(ctx, s, observe)
}
