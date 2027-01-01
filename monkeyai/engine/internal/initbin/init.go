package initbin

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

const Target = "/opt/monkeyai/bin/monkeyai-init"

var payload, decodeErr = base64.StdEncoding.DecodeString(encoded)
var Digest = digest(payload)

func digest(data []byte) string {
	if len(data) == 0 || decodeErr != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

type writer func(string, []byte, os.FileMode) error

func cachePath(root, expected string, create bool) (string, error) {
	if b, err := hex.DecodeString(expected); err != nil || len(b) != sha256.Size || hex.EncodeToString(b) != expected {
		return "", errors.New("初始化程序摘要无效")
	}
	dir := filepath.Join(root, "init-cache")
	if create {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return "", err
		}
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if real != dir || !info.IsDir() || info.Mode().Perm() != 0700 || !ok || st.Uid != uint32(os.Geteuid()) {
		return "", errors.New("初始化程序缓存目录不安全")
	}
	return filepath.Join(dir, expected), nil
}

// 先持久化，再宣告能力。已经下发但尚未创建实例的目标也可能引用此摘要。
func Retain(root string, write writer) error {
	path, err := cachePath(root, Digest, true)
	if err != nil {
		return err
	}
	return Ensure(path, Digest, write)
}

func Install(root, path, expected string, write writer) error {
	if err := Ensure(path, expected, write); !errors.Is(err, os.ErrNotExist) || expected == Digest {
		return err
	}
	cache, err := cachePath(root, expected, false)
	if err != nil {
		return err
	}
	data, err := read(cache, expected)
	if err != nil {
		return err
	}
	return write(path, data, 0555)
}

func Ensure(path, expected string, write writer) error {
	_, err := read(path, expected)
	if errors.Is(err, os.ErrNotExist) && write != nil && expected != "" && expected == Digest {
		if err = write(path, payload, 0555); err != nil {
			return err
		}
		_, err = read(path, expected)
	}
	return err
}

func read(path, expected string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0555 || info.Size() <= 0 || info.Size() > 16<<20 {
		return nil, errors.New("初始化程序类型或权限异常")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, info.Size()+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != info.Size() || expected == "" || digest(data) != expected {
		return nil, errors.New("初始化程序摘要不匹配")
	}
	return data, nil
}
