package database

import (
	"testing"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/tools/sqlcheck"
)

func TestQueriesUseSQLC(t *testing.T) {
	sqlcheck.Rules{
		Driver:   "internal/storage/postgres",
		Adapters: map[string]string{"kb": "internal/storage/postgres/kb"},
	}.Check(t, "../..")
}
