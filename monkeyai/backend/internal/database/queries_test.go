package database

import (
	"testing"

	"github.com/chaitin/MonkeyCode/monkeyai/backend/tools/sqlcheck"
)

func TestQueriesUseSQLC(t *testing.T) {
	sqlcheck.Check(t, "../..", "internal/storage/postgres/kb")
}
