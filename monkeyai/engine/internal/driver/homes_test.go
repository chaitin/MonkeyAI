package driver

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/dockerapi"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/initbin"
	"github.com/chaitin/MonkeyCode/monkeyai/engine/internal/lifecycle"
)

func TestRecoverImageProbe(t *testing.T) {
	for _, kind := range []string{"owned", "wrong-instance", "running", "mounted", "wrong-image", "renamed", "network", "legacy", "gc", "gc-busy"} {
		t.Run(kind, func(t *testing.T) {
			root, err := os.MkdirTemp("/tmp", "check-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(root)
			s := sample()
			s.SchemaVersion = lifecycle.SchemaV2
			id := strings.Repeat("b", 64)
			image := "sha256:" + strings.Repeat("c", 64)
			c := container{ID: id, Name: "/" + instanceKey(s) + "-check", Image: image}
			c.Config = Config{Image: image, Labels: labels(s), Entrypoint: []string{initbin.Target}, WorkingDir: "/"}
			c.Config.Labels[ownerLabel] = "image-check"
			c.HostConfig = HostConfig{NetworkMode: "none", Runtime: dockerapi.Runtime, ReadonlyRootfs: true, CapDrop: []string{"ALL"}, SecurityOpt: []string{"no-new-privileges:true"}}
			c.State.Status = "created"
			switch kind {
			case "running":
				c.State.Running = true
			case "wrong-instance":
				c.Config.Labels["io.monkeyai.instance"] = "another"
			case "wrong-image":
				c.Image = "other"
			case "mounted":
				c.HostConfig.Binds = []string{"/data:/data"}
			case "renamed":
				c.Name = "/user"
			case "network":
				c.HostConfig.NetworkMode = "bridge"
			case "legacy":
				c.Name = "/old_probe"
				delete(c.Config.Labels, "io.monkeyai.instance")
				delete(c.Config.Labels, fingerprintLabel)
			}
			socket := filepath.Join(root, "s")
			ln, err := net.Listen("unix", socket)
			if err != nil {
				t.Fatal(err)
			}
			var deleted atomic.Bool
			srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				p := strings.TrimPrefix(r.URL.Path, "/v1.47")
				switch {
				case r.Method == "GET" && p == "/containers/json":
					list := []containerRef{}
					if !deleted.Load() {
						list = append(list, containerRef{ID: id, Labels: c.Config.Labels})
					} else if kind == "gc-busy" {
						list = append(list, containerRef{Labels: labels(s)})
					}
					json.NewEncoder(w).Encode(list)
				case r.Method == "GET" && p == "/containers/"+id+"/json":
					json.NewEncoder(w).Encode(c)
				case r.Method == "DELETE" && p == "/containers/"+id && r.URL.Query().Get("force") == "false" && r.URL.Query().Get("v") == "false":
					deleted.Store(true)
					w.WriteHeader(204)
				default:
					t.Errorf("非预期调用 %s %s", r.Method, r.URL)
					w.WriteHeader(400)
				}
			})}
			go srv.Serve(ln)
			defer srv.Close()
			d := &Driver{root: root, client: dockerapi.New(socket)}
			defer d.Close()
			if strings.HasPrefix(kind, "gc") {
				s.DesiredState = lifecycle.DesiredDeleted
				refs, err := ReadReferences(t.Context(), d.client)
				if err != nil {
					t.Fatal(err)
				}
				if err := refs.check(t.Context(), d, s, nil, false); err != nil || deleted.Load() {
					t.Fatal("预检不应删除检查容器或阻止可回收计划", err)
				}
				err = refs.check(t.Context(), d, s, nil, true)
				if !deleted.Load() || (err != nil) != (kind == "gc-busy") {
					t.Fatal("正式清理后未复核其他引用", err)
				}
				return
			}
			if err := os.Mkdir(d.instanceDir(s), 0700); err != nil {
				t.Fatal(err)
			}
			for _, file := range []string{"homes.ready", "spec.json"} {
				if err := os.WriteFile(filepath.Join(d.instanceDir(s), file), []byte(fingerprint(s)), 0600); err != nil {
					t.Fatal(err)
				}
			}
			err = d.seedHomes(t.Context(), s, image, nil)
			want := kind == "owned" || kind == "legacy"
			if deleted.Load() != want || (err == nil) != want {
				t.Fatal("未正确区分残留探针和非托管容器", deleted.Load(), err)
			}
		})
	}
}

func TestSeedHomeNoOverwrite(t *testing.T) {
	for _, name := range []string{"home/alice/.profile", "home/alice/.ssh/id_rsa", "home/../escape", "home/alice/.bashrc"} {
		var buf bytes.Buffer
		tw := tar.NewWriter(&buf)
		for _, p := range []string{"home/", "home/alice/", name} {
			hdr := tar.Header{Name: p, Mode: 0700, Uid: os.Getuid(), Gid: os.Getgid(), Typeflag: tar.TypeDir}
			if p == name {
				hdr.Typeflag = tar.TypeReg
				if filepath.Base(name) == ".bashrc" {
					hdr.Typeflag = tar.TypeSymlink
					hdr.Linkname = "/etc/passwd"
				}
			}
			if err := tw.WriteHeader(&hdr); err != nil {
				t.Fatal(err)
			}
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		root := t.TempDir()
		dst, stage := filepath.Join(root, "dst"), filepath.Join(root, "stage")
		for _, dir := range []string{stage, dst} {
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
		}
		err := seedArchive(&buf, "/home", stage)
		if name != "home/alice/.profile" {
			if err == nil {
				t.Fatal("错误接收", name)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if err = commitHome(stage, dst); err != nil {
			t.Fatal(err)
		}
		if err = os.Mkdir(stage, 0700); err != nil {
			t.Fatal(err)
		}
		if err = commitHome(stage, dst); err == nil {
			t.Fatal("覆盖已有用户目录")
		}
		if _, err = os.Stat(filepath.Join(dst, "alice/.profile")); err != nil {
			t.Fatal(err)
		}
	}
}
