package mysqlmigration

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"

	appdb "ai_go/internal/database"

	drivermysql "github.com/go-sql-driver/mysql"
)

func TestVersionedMigrationsAgainstMySQL(t *testing.T) {
	requireMigrationIntegration(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	config := createMigrationDatabase(t, ctx)
	if err := Up(ctx, config); err != nil {
		t.Fatalf("Up() error = %v", err)
	}
	version, dirty, err := Version(ctx, config)
	if err != nil || version != currentSchemaVersion || dirty {
		t.Fatalf("Version() = %d, %t, %v", version, dirty, err)
	}
	if err := Steps(ctx, config, -1); err != nil {
		t.Fatalf("Steps(-1) error = %v", err)
	}
	checkDB, err := appdb.OpenSQLMySQL(ctx, config, false)
	if err != nil {
		t.Fatal(err)
	}
	ownerColumn, err := columnExists(ctx, checkDB, config.Database, "knowledge_documents", "user_id")
	_ = checkDB.Close()
	if err != nil || ownerColumn {
		t.Fatalf("document owner column after rollback = %t, %v", ownerColumn, err)
	}
	if err := Up(ctx, config); err != nil {
		t.Fatalf("second Up() error = %v", err)
	}
}

func TestVersionedMigrationsBaselineKnownUnversionedSchemas(t *testing.T) {
	requireMigrationIntegration(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	for _, test := range []struct {
		name        string
		lastVersion int
	}{
		{name: "legacy single-user", lastVersion: legacySchemaVersion},
		{name: "current tenant schema", lastVersion: currentSchemaVersion},
	} {
		t.Run(test.name, func(t *testing.T) {
			config := createMigrationDatabase(t, ctx)
			applyUnversionedSchema(t, ctx, config, test.lastVersion)
			version, dirty, err := Version(ctx, config)
			if err != nil || version != uint(test.lastVersion) || dirty {
				t.Fatalf("untracked Version() = %d, %t, %v", version, dirty, err)
			}
			untrackedDB, err := appdb.OpenSQLMySQL(ctx, config, false)
			if err != nil {
				t.Fatal(err)
			}
			tracked, err := tableExists(ctx, untrackedDB, config.Database, "schema_migrations")
			_ = untrackedDB.Close()
			if err != nil || tracked {
				t.Fatalf("Version() created schema_migrations = %t, %v", tracked, err)
			}
			if err := Up(ctx, config); err != nil {
				t.Fatalf("Up() error = %v", err)
			}
			version, dirty, err = Version(ctx, config)
			if err != nil || version != currentSchemaVersion || dirty {
				t.Fatalf("Version() = %d, %t, %v", version, dirty, err)
			}
			db, err := appdb.OpenSQLMySQL(ctx, config, false)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			users, err := tableExists(ctx, db, config.Database, "users")
			if err != nil {
				t.Fatal(err)
			}
			sessionOwner, err := columnExists(ctx, db, config.Database, "sessions", "user_id")
			if err != nil {
				t.Fatal(err)
			}
			documentOwner, err := columnExists(ctx, db, config.Database, "knowledge_documents", "user_id")
			if err != nil || !users || !sessionOwner || !documentOwner {
				t.Fatalf("migrated schema users=%t session_owner=%t document_owner=%t error=%v",
					users, sessionOwner, documentOwner, err)
			}
		})
	}
}

func requireMigrationIntegration(t *testing.T) {
	t.Helper()
	if os.Getenv("MYSQL_INTEGRATION_TEST") != "1" {
		t.Skip("set MYSQL_INTEGRATION_TEST=1 to run the MySQL migration test")
	}
}

func createMigrationDatabase(t *testing.T, ctx context.Context) appdb.MySQLConfig {
	t.Helper()
	host := migrationEnv("MYSQL_HOST", "127.0.0.1")
	port, err := strconv.Atoi(migrationEnv("MYSQL_PORT", "3306"))
	if err != nil {
		t.Fatal(err)
	}
	rootConfig := drivermysql.Config{
		User: "root", Passwd: migrationEnv("MYSQL_ROOT_PASSWORD", "ai_go_root_dev_password"),
		Net: "tcp", Addr: fmt.Sprintf("%s:%d", host, port), ParseTime: true,
	}
	rootDB, err := sql.Open("mysql", rootConfig.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	databaseName := fmt.Sprintf("ai_go_migration_%d", time.Now().UnixNano())
	if _, err := rootDB.ExecContext(ctx, "CREATE DATABASE "+databaseName+" CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci"); err != nil {
		_ = rootDB.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = rootDB.ExecContext(context.Background(), "DROP DATABASE "+databaseName)
		_ = rootDB.Close()
	})
	return appdb.MySQLConfig{
		Host: host, Port: port, Database: databaseName, User: "root", Password: rootConfig.Passwd,
		ConnectTimeout: 5 * time.Second, MaxOpenConns: 2, MaxIdleConns: 1, ConnMaxLifetime: time.Minute,
	}
}

func applyUnversionedSchema(t *testing.T, ctx context.Context, config appdb.MySQLConfig, lastVersion int) {
	t.Helper()
	db, err := appdb.OpenSQLMySQL(ctx, config, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	names := []string{
		"000001_create_sessions.up.sql",
		"000002_create_messages.up.sql",
		"000003_create_documents.up.sql",
		"000004_create_users.up.sql",
		"000005_add_session_ownership.up.sql",
		"000006_add_document_ownership.up.sql",
	}
	for index := 0; index < lastVersion; index++ {
		statement, err := migrationFiles.ReadFile("sql/" + names[index])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, string(statement)); err != nil {
			t.Fatalf("apply unversioned migration %d: %v", index+1, err)
		}
	}
}

func migrationEnv(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
