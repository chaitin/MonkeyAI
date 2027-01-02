package selftest

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

func prepareSelftestDev(rootfs string) error {
	dev := filepath.Join(rootfs, "dev")
	if err := os.Mkdir(dev, 0755); err != nil {
		return err
	}
	// 没有初始控制台时，Go 在 PID 1 进入 main、挂载 devtmpfs 前就会打开 /dev/null。
	return unix.Mknod(filepath.Join(dev, "null"), unix.S_IFCHR|0600, int(unix.Mkdev(1, 3)))
}
