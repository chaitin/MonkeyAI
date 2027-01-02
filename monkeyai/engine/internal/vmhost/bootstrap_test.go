package vmhost

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/control"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/guest"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/lifecycle"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/standalone"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSchemaV2Bootstrap(t *testing.T) {
	raw, err := os.ReadFile("../../guest/bootstrap.sh")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, b := range [][]byte{raw, []byte("monkeyai.schema_version=20 "), []byte("monkeyai.guest=1 ")} {
		if err := os.WriteFile(filepath.Join(dir, "guest-bootstrap"), b, 0700); err != nil {
			t.Fatal(err)
		}
		r := release{Files: map[string]string{"guest-bootstrap": fmt.Sprintf("%x", sha256.Sum256(b))}}
		if supportsSchemaV2(dir, r) != (string(b) == string(raw)) {
			t.Fatal("错误判断 Guest 对 V2 的支持")
		}
		if supportsSchemaV2(dir, release{}) {
			t.Fatal("未校验组件摘要")
		}
	}
}

type bootstrapGuest struct {
	guest.Backend
	version    string
	versionErr error
	installs   int
}

func (b *bootstrapGuest) Version(context.Context) (string, error) { return b.version, b.versionErr }
func (b *bootstrapGuest) Install(_ context.Context, r lifecycle.RuntimePackage, body io.Reader) error {
	tr := tar.NewReader(body)
	h, err := tr.Next()
	if err != nil {
		return err
	}
	raw, err := io.ReadAll(tr)
	if err != nil || h.Name != "monkeyai-runtime" || string(raw) != "payload" {
		return errors.New("安装包不符")
	}
	b.version, b.versionErr = r.Version, nil
	b.installs++
	return nil
}
func (b *bootstrapGuest) Status(context.Context) (standalone.Status, error) {
	return standalone.Status{}, b.versionErr
}
func TestBootstrapWithoutPreinstalledRuntime(t *testing.T) {
	for _, tc := range []struct {
		name       string
		versionErr error
		ok         bool
	}{{"missing", guest.ErrRuntimeMissing, true}, {"broken", errors.New("损坏的已安装版本"), false}} {
		t.Run(tc.name, func(t *testing.T) {
			b := &bootstrapGuest{versionErr: tc.versionErr}
			binding := guest.Binding{EnvironmentID: "env", InstanceID: "instance", BootID: "boot"}
			service, err := guest.NewService(binding, b)
			if err != nil {
				t.Fatal(err)
			}
			gs := httptest.NewServer(service)
			defer gs.Close()
			c, err := guest.NewClient(binding, func(ctx context.Context) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "tcp", gs.Listener.Addr().String())
			})
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			files := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/host/v1/runtime-releases/26.1.1/amd64/monkeyai-runtime" {
					http.NotFound(w, r)
					return
				}
				w.(http.Flusher).Flush()
				time.Sleep(100 * time.Millisecond) // 模拟响应体传输超过控制请求的期限。
				fmt.Fprint(w, "payload")
			}))
			defer files.Close()
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			d := Driver{data: root, client: &control.Client{URL: files.URL, HTTP: files.Client()}}
			const controlTimeout = 20 * time.Millisecond
			d.client.HTTP.Timeout = controlTimeout
			pkg := lifecycle.RuntimePackage{Version: "26.1.1", Architecture: "amd64", RuntimeRevision: strings.Repeat("a", 40), EngineRevision: strings.Repeat("b", 40), Files: map[string]lifecycle.RuntimeFile{"monkeyai-runtime": {SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("payload"))), Size: 7}}}
			spec := lifecycle.Spec{RuntimePackage: &pkg}
			_, err = d.guestStatus(t.Context(), c, spec)
			if d.client.HTTP.Timeout != controlTimeout {
				t.Fatal("下载改变了控制请求的超时")
			}
			if (err == nil) != tc.ok {
				t.Fatal(err)
			}
			if tc.ok {
				if _, err = d.guestStatus(t.Context(), c, spec); err != nil || b.installs != 1 {
					t.Fatalf("匹配版本不应重装: %d %v", b.installs, err)
				}
			} else if b.installs != 0 {
				t.Fatal("查询错误触发安装")
			}
		})
	}
}
