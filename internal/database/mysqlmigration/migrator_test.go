package mysqlmigration

import (
	"io/fs"
	"sort"
	"testing"
)

func TestEmbeddedMigrationSequenceIsComplete(t *testing.T) {
	entries, err := fs.ReadDir(migrationFiles, "sql")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		if !entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	want := []string{
		"000001_create_sessions.down.sql", "000001_create_sessions.up.sql",
		"000002_create_messages.down.sql", "000002_create_messages.up.sql",
		"000003_create_documents.down.sql", "000003_create_documents.up.sql",
		"000004_create_users.down.sql", "000004_create_users.up.sql",
		"000005_add_session_ownership.down.sql", "000005_add_session_ownership.up.sql",
		"000006_add_document_ownership.down.sql", "000006_add_document_ownership.up.sql",
	}
	if len(names) != len(want) {
		t.Fatalf("migration files = %v, want %v", names, want)
	}
	for index := range want {
		if names[index] != want[index] {
			t.Fatalf("migration file %d = %q, want %q", index, names[index], want[index])
		}
	}
}
