package lifecycle

import (
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"regexp"
	"strings"
)

var identifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,127}$`)
var imageDigest = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
var imageName = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]*@sha256:[a-f0-9]{64}$`)
var imageTag = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]*:[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)

type DesiredState string

const (
	DesiredRunning DesiredState = "running"
	DesiredStopped DesiredState = "stopped"
	DesiredDeleted DesiredState = "deleted"
)

type Phase string

const (
	PhasePending   Phase = "pending"
	PhasePreparing Phase = "preparing"
	PhaseStarting  Phase = "starting"
	PhaseRunning   Phase = "running"
	PhaseStopping  Phase = "stopping"
	PhaseStopped   Phase = "stopped"
	PhaseFailed    Phase = "failed"
	PhaseDeleting  Phase = "deleting"
	PhaseDeleted   Phase = "deleted"
)

// Spec 不允许传入宿主路径、任意挂载或底层运行时参数。
type Runtime struct {
	Server   string `json:"server"`
	ServerID string `json:"server_id"`
	UserID   string `json:"user_id"`
}
type VirtualMachine struct {
	Architecture string `json:"architecture"`
	BundleSHA256 string `json:"bundle_sha256"`
	DiskBytes    int64  `json:"disk_bytes"`
}

func (v VirtualMachine) Validate() error {
	if (v.Architecture != "amd64" && v.Architecture != "arm64") || !runtimeSHA.MatchString(v.BundleSHA256) {
		return errors.New("虚拟机架构或固定组件摘要无效")
	}
	if v.DiskBytes < 64<<20 || v.DiskBytes > 16<<40 || v.DiskBytes%4096 != 0 {
		return errors.New("虚拟磁盘容量无效")
	}
	return nil
}

const (
	SchemaV1 = 1
	SchemaV2 = 2
)

// V1 规范化为省略字段，保持历史实例指纹和删除回执不变。
type SchemaVersion int

func (v *SchemaVersion) UnmarshalJSON(raw []byte) error {
	switch string(raw) {
	case "1":
		*v = 0
	case "2":
		*v = SchemaV2
	default:
		return errors.New("不支持的环境规格版本")
	}
	return nil
}

type Spec struct {
	SchemaVersion       SchemaVersion   `json:"schema_version,omitempty"`
	InitDigest          string          `json:"init_digest,omitempty"`
	VirtualMachine      *VirtualMachine `json:"virtual_machine,omitempty"`
	RuntimePackage      *RuntimePackage `json:"runtime_package,omitempty"`
	SandboxRoot         bool            `json:"sandbox_root,omitempty"`
	PersistentContainer bool            `json:"persistent_container,omitempty"`
	Runtime             *Runtime        `json:"runtime,omitempty"`
	EnvironmentID       string          `json:"environment_id"`
	InstanceID          string          `json:"instance_id"`
	Generation          int64           `json:"generation"`
	DesiredState        DesiredState    `json:"desired_state"`
	Driver              string          `json:"driver"`
	Image               string          `json:"image"`
	ImageDigest         string          `json:"image_digest"`
	Resource            Resource        `json:"resource"`
	Volumes             []Volume        `json:"volumes"`
	NetworkPolicy       string          `json:"network_policy"`
}

type Resource struct {
	CPUMillis      int64 `json:"cpu_millis"`
	MemoryBytes    int64 `json:"memory_bytes"`
	HostTasks      int64 `json:"host_tasks"`
	TemporaryBytes int64 `json:"temporary_bytes"`
}
type Volume struct {
	ID      string `json:"id"`
	Purpose string `json:"purpose"`
	Bytes   int64  `json:"bytes"` // 兼容旧协议，不实施磁盘配额。
	Inodes  int64  `json:"inodes"`
}

func (v Volume) Target() string {
	switch v.Purpose {
	case "workspace":
		return "/workspace"
	case "home":
		return "/home/monkey"
	case "root_home":
		return "/root"
	case "home_tree":
		return "/home"
	case "runtime":
		return "/var/lib/monkeyai"
	}
	return ""
}
func (s Spec) DigestReference() string {
	if imageName.MatchString(s.Image) {
		return s.Image
	}
	index := strings.LastIndexByte(s.Image, ':')
	if index < 0 {
		return ""
	}
	return s.Image[:index] + "@" + s.ImageDigest
}
func (s Spec) RetainsInstance() bool {
	return s.PersistentContainer || s.Driver == "firecracker" && s.VirtualMachine != nil
}

func (s Spec) Validate() error {
	if s.SchemaVersion != 0 && s.SchemaVersion != SchemaV1 && s.SchemaVersion != SchemaV2 {
		return errors.New("不支持的环境规格版本")
	}
	rootContainer := s.SchemaVersion == SchemaV2 && s.Driver == "gvisor"
	if rootContainer {
		if !s.SandboxRoot || !runtimeSHA.MatchString(s.InitDigest) {
			return errors.New("V2 容器需要沙箱 root 和固定初始化程序摘要")
		}
	} else if s.InitDigest != "" {
		return errors.New("此规格不允许指定容器初始化程序")
	}
	if s.SchemaVersion == SchemaV2 && s.Runtime == nil {
		return errors.New("V2 规格需要独立运行时")
	}
	if s.SandboxRoot && !s.PersistentContainer {
		return errors.New("沙箱 root 需要持久容器")
	}
	if s.RuntimePackage != nil {
		if s.Runtime == nil || !s.RetainsInstance() {
			return errors.New("runtime 更新需要持久容器及 standalone 配置")
		}
		if err := s.RuntimePackage.Validate(); err != nil {
			return err
		}
	}
	if !identifier.MatchString(s.EnvironmentID) || !identifier.MatchString(s.InstanceID) {
		return errors.New("环境或实例标识无效")
	}
	if s.Generation < 1 {
		return errors.New("配置代次必须为正数")
	}
	if s.DesiredState != DesiredRunning && s.DesiredState != DesiredStopped && s.DesiredState != DesiredDeleted {
		return errors.New("目标状态无效")
	}
	if s.Driver != "gvisor" && s.Driver != "firecracker" {
		return errors.New("不支持的执行驱动")
	}
	if s.Driver == "firecracker" {
		if s.VirtualMachine == nil || s.PersistentContainer {
			return errors.New("Firecracker必须使用明确的虚拟机规格，不能伪装持久容器")
		}
		if err := s.VirtualMachine.Validate(); err != nil {
			return err
		}
		if s.Resource.CPUMillis > 32000 || s.Resource.MemoryBytes%(1<<20) != 0 {
			return errors.New("首版Firecracker最多32vCPU，内存须按MiB对齐")
		}
	} else if s.VirtualMachine != nil {
		return errors.New("gVisor不接受虚拟机规格")
	}
	if !imageDigest.MatchString(s.ImageDigest) || (!imageName.MatchString(s.Image) && !imageTag.MatchString(s.Image)) || (imageName.MatchString(s.Image) && !strings.HasSuffix(s.Image, "@"+s.ImageDigest)) || strings.EqualFold(s.Image[strings.LastIndexByte(s.Image, ':')+1:], "latest") || len(s.Image) > 512 {
		return errors.New("镜像必须使用一致的仓库引用和固定 sha256 摘要")
	}
	if s.Runtime != nil {
		u, err := url.Parse(s.Runtime.Server)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery || !identifier.MatchString(s.Runtime.UserID) || !identifier.MatchString(s.Runtime.ServerID) || s.NetworkPolicy != "public-only" {
			return errors.New("运行时身份或后台网络配置无效")
		}
	}
	r := s.Resource
	if r.CPUMillis < 100 || r.CPUMillis > 256000 || r.MemoryBytes < 256<<20 || r.MemoryBytes > 1<<40 || r.HostTasks < 64 || r.HostTasks > 65536 || r.TemporaryBytes < 16<<20 || r.TemporaryBytes > r.MemoryBytes/2 || r.TemporaryBytes%4096 != 0 {
		return errors.New("资源规格无效")
	}
	if s.NetworkPolicy != "isolated" && s.NetworkPolicy != "public-only" {
		return errors.New("不支持的网络策略")
	}
	count := 3
	if rootContainer {
		count = 4
	}
	if len(s.Volumes) != count {
		return errors.New("持久卷数量与执行配置不匹配")
	}
	ids, purposes := map[string]bool{}, map[string]bool{}
	for _, v := range s.Volumes {
		if !identifier.MatchString(v.ID) || ids[v.ID] || v.Target() == "" || purposes[v.Purpose] {
			return errors.New("持久卷标识、用途或配额无效")
		}
		ids[v.ID], purposes[v.Purpose] = true, true
	}
	if !purposes["workspace"] || !purposes["runtime"] || purposes["home"] == rootContainer || purposes["home_tree"] != rootContainer || purposes["root_home"] != rootContainer {
		return errors.New("持久卷用途与执行配置不匹配")
	}
	return nil
}
func Decode(r io.Reader) (Spec, error) {
	raw, err := io.ReadAll(io.LimitReader(r, (64<<10)+1))
	if err != nil {
		return Spec{}, err
	}
	if len(raw) > 64<<10 {
		return Spec{}, errors.New("环境规格超过 64 KiB")
	}
	if err := fields(json.NewDecoder(strings.NewReader(string(raw)))); err != nil {
		return Spec{}, err
	}
	d := json.NewDecoder(strings.NewReader(string(raw)))
	d.DisallowUnknownFields()
	var s Spec
	if err := d.Decode(&s); err != nil {
		return s, err
	}
	if d.Decode(new(any)) != io.EOF {
		return s, errors.New("规格必须只包含一个 JSON 对象")
	}
	return s, s.Validate()
}
