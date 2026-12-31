package database

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/tools/sqlcheck"
)

func TestQueriesUseSQLC(t *testing.T) {
	sqlcheck.Rules{
		Driver:   "internal/storage/postgres",
		Adapters: map[string]string{"kb": "internal/storage/postgres/kb"},
	}.Check(t, "../..")
}

func TestKnowledgeStorageDependencies(t *testing.T) {
	cmd := exec.CommandContext(t.Context(), "go", "list", "-mod=readonly", "-deps", "../storage/postgres/kb")
	output, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	const resource = "github.com/chaitin/MonkeyCode/monkeyai/backend/internal/resource"
	for _, dep := range strings.Fields(string(output)) {
		if dep == resource || strings.HasPrefix(dep, resource+"/") {
			t.Errorf("知识库 PG 适配器不应直接或间接依赖 %s", dep)
		}
	}
}
