package selftest

import (
	"errors"
	"fmt"

	"golang.org/x/sys/unix"
)

// runsc delete 只回收容器，--network=none 的共享挂载属于本次独立的 runsc 根目录。
func unmountNullNetNS(root string) error {
	dir, err := unix.Open(root, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if errors.Is(err, unix.ENOENT) {
		return nil
	}
	if err != nil {
		return err
	}
	defer unix.Close(dir)
	fd, err := unix.Openat(dir, "null-netns", unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if errors.Is(err, unix.ENOENT) {
		return nil
	}
	if err != nil {
		return err
	}
	mounted, err := isNetworkNamespace(fd)
	// 先释放对挂载点的引用，否则普通卸载会被自己的文件描述符阻塞。
	if err = errors.Join(err, unix.Close(fd)); err != nil || !mounted {
		return err
	}
	return unix.Unmount(fmt.Sprintf("/proc/self/fd/%d/null-netns", dir), unix.UMOUNT_NOFOLLOW)
}

func isNetworkNamespace(fd int) (bool, error) {
	var fs unix.Statfs_t
	if err := unix.Fstatfs(fd, &fs); err != nil {
		return false, err
	}
	if fs.Type != unix.NSFS_MAGIC {
		return false, nil
	}
	kind, err := unix.IoctlRetInt(fd, unix.NS_GET_NSTYPE)
	if err != nil {
		return false, err
	}
	if kind != unix.CLONE_NEWNET {
		return false, errors.New("拒绝卸载非网络命名空间")
	}
	return true, nil
}
