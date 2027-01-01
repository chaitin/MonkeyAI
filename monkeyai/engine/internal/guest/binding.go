package guest

import (
	"errors"
	"strings"
)

func isSchemaV2(commandline string) bool {
	for _, part := range strings.Fields(commandline) {
		if part == "monkeyai.schema_version=2" {
			return true
		}
	}
	return false
}

func workDir(commandline string) string {
	if isSchemaV2(commandline) {
		return "/root"
	}
	return "/workspace"
}

func ParseBinding(commandline string) (Binding, error) {
	values := map[string]string{}
	for _, part := range strings.Fields(commandline) {
		key, value, ok := strings.Cut(part, "=")
		if !strings.HasPrefix(key, "monkeyai.") {
			continue
		}
		if !ok || value == "" {
			return Binding{}, errors.New("虚拟机启动身份参数缺失")
		}
		if _, exists := values[key]; exists {
			return Binding{}, errors.New("虚拟机启动身份参数重复")
		}
		values[key] = value
	}
	switch values["monkeyai.schema_version"] {
	case "", "1", "2":
	default:
		return Binding{}, errors.New("虚拟机不支持该环境规格版本")
	}
	if values["monkeyai.guest"] != "1" {
		return Binding{}, errors.New("未确认处于平台管理的开发虚拟机内")
	}
	b := Binding{EnvironmentID: values["monkeyai.environment"], InstanceID: values["monkeyai.instance"], BootID: values["monkeyai.boot"]}
	return b, b.Validate()
}
