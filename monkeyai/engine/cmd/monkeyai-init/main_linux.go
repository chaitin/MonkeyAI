// 容器内只提供 PID 1 和运行时标准流转发，不包含宿主控制逻辑。
package main

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	if len(os.Args) > 2 && os.Args[1] == "serve-logs" {
		if err := forward(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "启动运行时失败:", err)
			os.Exit(1)
		}
		return
	}
	if os.Getpid() != 1 || len(os.Args) != 1 {
		os.Exit(2)
	}
	signals := make(chan os.Signal, 16)
	signal.Notify(signals, syscall.SIGCHLD, syscall.SIGINT, syscall.SIGTERM)
	var deadline <-chan time.Time
	for {
		select {
		case sig := <-signals:
			if sig == syscall.SIGCHLD {
				reap()
				continue
			}
			if deadline == nil {
				// 仅在独立 PID 命名空间的 PID 1 转发信号，给 Docker 的停止超时留出余量。
				if err := syscall.Kill(-1, sig.(syscall.Signal)); errors.Is(err, syscall.ESRCH) {
					return
				}
				deadline = time.After(5 * time.Second)
			}
		case <-deadline:
			reap()
			return
		}
	}
}

func reap() {
	for {
		pid, err := syscall.Wait4(-1, nil, syscall.WNOHANG, nil)
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		if pid <= 0 {
			return
		}
	}
}

func forward(args []string) error {
	for _, fd := range []int{1, 2} {
		f, err := os.OpenFile(fmt.Sprintf("/proc/1/fd/%d", fd), os.O_WRONLY|os.O_APPEND, 0)
		if err != nil {
			return err
		}
		err = syscall.Dup3(int(f.Fd()), fd, 0)
		f.Close()
		if err != nil {
			return err
		}
	}
	return syscall.Exec(args[0], args, os.Environ())
}
