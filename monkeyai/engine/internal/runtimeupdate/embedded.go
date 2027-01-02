package runtimeupdate

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"debug/elf"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"

	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/lifecycle"
)

type bundleInfo struct {
	Schema            int
	Development       bool
	Version, OS, Arch string
	RuntimeRevision   string `json:"runtimeRevision"`
	EngineRevision    string `json:"engineRevision"`
	LicenseSHA256     string `json:"licenseSha256"`
	EngineSHA256      string `json:"engineSha256"`
	EngineSize        int64  `json:"engineSize"`
}

// PrepareEmbedded 只读取下载器已校验的官方单文件，不在宿主或客户镜像中执行安装程序。
func PrepareEmbedded(ctx context.Context, payload, destination string, release lifecycle.RuntimePackage, _ []string) (lifecycle.RuntimePackage, error) {
	if err := release.Validate(); err != nil || !release.SingleFile() {
		return release, errors.New("需要官方单文件 Runtime")
	}
	file, err := elf.Open(payload)
	if err != nil {
		return release, err
	}
	defer file.Close()
	table, assets := file.Section(".data"), file.Section(".noptrdata")
	if file.Class != elf.ELFCLASS64 || file.Data != elf.ELFDATA2LSB || file.Machine != elfMachine(release.Architecture) || table == nil || assets == nil || table.ReaderAt == nil || assets.ReaderAt == nil || table.Size > 4<<20 || assets.Size > 512<<20 {
		return release, errors.New("不支持的 Runtime 内嵌资源格式或架构")
	}
	data, err := table.Data()
	if err != nil {
		return release, err
	}
	parts, err := embeddedSlices(data, assets)
	if err != nil {
		return release, err
	}
	return expandBundle(ctx, parts, destination, release)
}

// 官方 Linux Go ELF 把 go:embed 的 []byte 描述符放在 .data，内容在 .noptrdata。
// 只接受节内的定长切片，不依赖链接地址、资源顺序或固定偏移。
func embeddedSlices(data []byte, assets *elf.Section) ([]*io.SectionReader, error) {
	var parts []*io.SectionReader
	budget := 2 * assets.Size
	for ; len(data) >= 24; data = data[8:] {
		addr, size, capacity := binary.LittleEndian.Uint64(data), binary.LittleEndian.Uint64(data[8:]), binary.LittleEndian.Uint64(data[16:])
		if size == 0 || size != capacity || size > assets.Size || addr < assets.Addr || addr-assets.Addr > assets.Size-size {
			continue
		}
		if len(parts) >= 1024 || size > budget {
			return nil, errors.New("Runtime 内嵌资源超过读取预算")
		}
		budget -= size
		parts = append(parts, io.NewSectionReader(assets.ReaderAt, int64(addr-assets.Addr), int64(size)))
	}
	return parts, nil
}

func expandBundle(ctx context.Context, parts []*io.SectionReader, dst string, release lifecycle.RuntimePackage) (lifecycle.RuntimePackage, error) {
	var info bundleInfo
	var metadata, license []byte
	var engine *io.SectionReader
	for _, part := range parts {
		if part.Size() > 16<<10 {
			continue
		}
		raw, err := io.ReadAll(io.NewSectionReader(part, 0, part.Size()))
		if err != nil {
			return release, err
		}
		var b bundleInfo
		if json.Unmarshal(raw, &b) != nil || b.Schema != 1 || b.Development || b.OS != "linux" || b.Arch != release.Architecture || b.Version != release.Version || b.RuntimeRevision != release.RuntimeRevision || b.EngineRevision != release.EngineRevision {
			continue
		}
		if metadata != nil || b.EngineSize < 1 || b.EngineSize > 512<<20 {
			return release, errors.New("Runtime 内嵌清单重复或引擎大小无效")
		}
		info, metadata = b, raw
	}
	if metadata == nil {
		return release, errors.New("未找到匹配官方版本及修订的 Runtime 内嵌清单")
	}
	for _, part := range parts {
		if err := ctx.Err(); err != nil {
			return release, err
		}
		if part.Size() <= 8<<20 && license == nil {
			raw, err := io.ReadAll(io.NewSectionReader(part, 0, part.Size()))
			if err != nil {
				return release, err
			}
			sum := sha256.Sum256(raw)
			if hex.EncodeToString(sum[:]) == info.LicenseSHA256 {
				license = raw
			}
		}
		var magic [3]byte
		var size [4]byte
		if part.Size() >= 18 && readAt(part, magic[:], 0) && magic == [3]byte{0x1f, 0x8b, 8} && readAt(part, size[:], part.Size()-4) && int64(binary.LittleEndian.Uint32(size[:])) == info.EngineSize {
			if engine != nil {
				return release, errors.New("Runtime 内嵌引擎不唯一")
			}
			engine = part
		}
	}
	if license == nil || engine == nil {
		return release, errors.New("Runtime 内嵌引擎或许可证不匹配")
	}
	gz, err := gzip.NewReader(engine)
	if err != nil {
		return release, err
	}
	defer gz.Close()
	release.Files = maps.Clone(release.Files)
	for name, src := range map[string]io.Reader{"ohmyagent": gz, "bundle.json": bytes.NewReader(metadata), "LICENSES.txt": bytes.NewReader(license)} {
		if err := ctx.Err(); err != nil {
			return release, err
		}
		mode := os.FileMode(0644)
		if name == "ohmyagent" {
			mode = 0755
			src = io.LimitReader(src, info.EngineSize+1)
		}
		out, err := os.OpenFile(filepath.Join(dst, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if err != nil {
			return release, err
		}
		hash := sha256.New()
		n, copyErr := io.Copy(io.MultiWriter(out, hash), src)
		if err := errors.Join(copyErr, out.Chmod(mode), out.Sync(), out.Close()); err != nil {
			return release, err
		}
		release.Files[name] = lifecycle.RuntimeFile{SHA256: hex.EncodeToString(hash.Sum(nil)), Size: n}
	}
	if f := release.Files["ohmyagent"]; f.Size != info.EngineSize || f.SHA256 != info.EngineSHA256 {
		return release, errors.New("Runtime 内嵌引擎摘要或大小不匹配")
	}
	return release, nil
}

func readAt(r io.ReaderAt, buf []byte, off int64) bool {
	_, err := r.ReadAt(buf, off)
	return err == nil
}
