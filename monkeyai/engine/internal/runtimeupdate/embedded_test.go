package runtimeupdate

import (
	"bytes"
	"compress/gzip"
	"debug/elf"
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/control"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/lifecycle"
)

func TestEmbeddedRuntime(t *testing.T) {
	for _, mode := range []string{"official", "revision", "license", "engine", "truncated", "duplicate"} {
		t.Run(mode, func(t *testing.T) {
			release, files := officialPackageFixture("26.12.1")
			release.Files = map[string]lifecycle.RuntimeFile{"monkeyai-runtime": release.Files["monkeyai-runtime"]}
			var info bundleInfo
			if err := json.Unmarshal(files["bundle.json"], &info); err != nil {
				t.Fatal(err)
			}
			info.Schema = 1
			if mode == "revision" {
				info.EngineRevision = "wrong"
			}
			if mode == "license" {
				files["LICENSES.txt"] = []byte("other")
			}
			if mode == "engine" {
				info.EngineSHA256 = control.Digest(nil)
			}
			metadata, _ := json.Marshal(info)
			var packed, table, blobs bytes.Buffer
			gz := gzip.NewWriter(&packed)
			_, _ = gz.Write(files["ohmyagent"])
			if err := gz.Close(); err != nil {
				t.Fatal(err)
			}
			const base = 0x12340000
			add := func(data []byte) {
				n := uint64(len(data))
				_ = binary.Write(&table, binary.LittleEndian, [4]uint64{uint64(base + blobs.Len()), n, n, 0})
				blobs.Write(data)
			}
			add(files["LICENSES.txt"])
			add(packed.Bytes())
			add(metadata)
			if mode == "duplicate" {
				add(metadata)
			}
			size := blobs.Len()
			if mode == "truncated" {
				size--
			}
			section := &elf.Section{SectionHeader: elf.SectionHeader{Addr: base, Size: uint64(size)}, ReaderAt: bytes.NewReader(blobs.Bytes())}
			parts, err := embeddedSlices(table.Bytes(), section)
			if err != nil {
				t.Fatal(err)
			}
			dst := t.TempDir()
			got, err := expandBundle(t.Context(), parts, dst, release)
			if mode != "official" {
				if err == nil {
					t.Fatal("接收了损坏的内嵌资源")
				}
				return
			}
			if err != nil || got.Validate() != nil || !release.SingleFile() || got.SingleFile() {
				t.Fatal(got, err)
			}
			raw, err := os.ReadFile(filepath.Join(dst, "ohmyagent"))
			if err != nil || !bytes.Equal(raw, files["ohmyagent"]) {
				t.Fatal("内嵌引擎内容变化", err)
			}
		})
	}
}

func TestOfficialEmbeddedRelease(t *testing.T) {
	root := os.Getenv("MONKEYAI_RUNTIME_RELEASE_TEST_DIR")
	if root == "" {
		t.Skip("指定含 amd64 和 arm64 的官方 Runtime 版本目录进行实包验证")
	}
	for _, arch := range []string{"amd64", "arm64"} {
		t.Run(arch, func(t *testing.T) {
			dir := filepath.Join(root, arch)
			raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
			if err != nil {
				t.Fatal(err)
			}
			var release lifecycle.RuntimePackage
			if err = json.Unmarshal(raw, &release); err != nil || release.Architecture != arch || !release.SingleFile() || release.Validate() != nil {
				t.Fatal("清单不匹配", err)
			}
			dst := t.TempDir()
			file := filepath.Join(dst, "monkeyai-runtime")
			src, err := os.Open(filepath.Join(dir, "monkeyai-runtime"))
			if err != nil {
				t.Fatal(err)
			}
			defer src.Close()
			out, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0755)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = io.Copy(out, src); err != nil {
				t.Fatal(err)
			}
			if err = out.Close(); err != nil {
				t.Fatal(err)
			}
			if err = validateFiles(dst, release, true); err != nil {
				t.Fatal(err)
			}
			full, err := PrepareEmbedded(t.Context(), file, dst, release, nil)
			if err != nil {
				t.Fatal(err)
			}
			if err = validateFiles(dst, full, true); err != nil {
				t.Fatal(err)
			}
			if err = validateBinaries(dst, full); err != nil {
				t.Fatal(err)
			}
			t.Log(arch, full.Version, full.Files["ohmyagent"])
		})
	}
}
