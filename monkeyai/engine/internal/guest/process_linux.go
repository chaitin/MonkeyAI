//go:build linux

package guest

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"syscall"

	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/runtimeupdate"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/standalone"
	"golang.org/x/sys/unix"
)

func runtimeCommand(ctx context.Context, args []string) (*exec.Cmd, error) {
	if os.Geteuid() != 0 || os.Getegid() != 0 {
		return nil, errors.New("虚拟机管理服务需要以 root:root 运行")
	}
	if !rootDiskReady() {
		return nil, errors.New("持久根磁盘未就绪，禁止初始化或执行runtime")
	}
	binary := standalone.Binary
	manager := runtimeupdate.New("/var/lib/monkeyai", nil)
	current := manager.Current
	if len(args) == 1 && args[0] == "version" {
		current = manager.Inspect
	}
	files, err := current()
	if err != nil {
		return nil, err
	}
	if files.Binary != "" {
		binary = files.Binary
		args = append([]string(nil), args...)
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "--engine-bin" {
				args[i+1] = files.Engine
			}
		}
	}
	line, err := os.ReadFile("/proc/cmdline")
	if err != nil {
		return nil, err
	}
	dir := workDir(string(line))
	if dir == "/root" && files.Binary == "" {
		return nil, ErrRuntimeMissing
	}
	command := exec.CommandContext(ctx, binary, args...)
	command.Dir = dir
	command.Env = []string{"PATH=/opt/monkeyai:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "HOME=/root", "USER=root", "LOGNAME=root", "LANG=C.UTF-8"}
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
	return command, nil
}
func rootDiskReady() bool {
	raw, err := os.ReadFile("/proc/cmdline")
	if err != nil {
		return false
	}
	if _, err := ParseBinding(string(raw)); err != nil {
		return false
	}
	var base, state unix.Stat_t
	if unix.Stat("/", &base) != nil || unix.Stat("/var/lib/monkeyai", &state) != nil || base.Dev != state.Dev {
		return false
	}
	var fs unix.Statfs_t
	if unix.Statfs("/", &fs) != nil || fs.Type != unix.EXT4_SUPER_MAGIC || fs.Flags&unix.ST_RDONLY != 0 {
		return false
	}
	paths := []string{"/workspace", "/root", "/var/lib/monkeyai/state"}
	if workDir(string(raw)) == "/root" {
		paths = append(paths, "/home")
	}
	for _, path := range paths {
		var st unix.Stat_t
		if unix.Lstat(path, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFDIR || st.Dev != state.Dev {
			return false
		}
	}
	return true
}
func shutdownVM(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !rootDiskReady() {
		return errors.New("未确认虚拟机持久根盘身份，拒绝关机")
	}
	unix.Sync()
	return unix.Reboot(unix.LINUX_REBOOT_CMD_POWER_OFF)
}
