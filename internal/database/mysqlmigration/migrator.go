// Package mysqlmigration applies the embedded, versioned MySQL schema.
package mysqlmigration

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"

	appdb "ai_go/internal/database"

	"github.com/golang-migrate/migrate/v4"
	migratemysql "github.com/golang-migrate/migrate/v4/database/mysql"
	"github.com/golang-migrate/migrate/v4/source/iofs"
)

const (
	legacySchemaVersion  = 3
	currentSchemaVersion = 6
)

var ErrIncompatibleUnversionedSchema = errors.New("unversioned MySQL schema is incomplete or incompatible")

//go:embed sql/*.sql
var migrationFiles embed.FS

func Up(ctx context.Context, config appdb.MySQLConfig) error {
	return run(ctx, config, func(instance *migrate.Migrate) error {
		return instance.Up()
	})
}

// Steps moves the schema by the requested number of versions. Positive values
// migrate up and negative values roll back.
func Steps(ctx context.Context, config appdb.MySQLConfig, steps int) error {
	if steps == 0 {
		return fmt.Errorf("migration steps must not be zero")
	}
	return run(ctx, config, func(instance *migrate.Migrate) error {
		return instance.Steps(steps)
	})
}

func Version(ctx context.Context, config appdb.MySQLConfig) (uint, bool, error) {
	db, err := appdb.OpenSQLMySQL(ctx, config, false)
	if err != nil {
		return 0, false, err
	}
	defer db.Close()
	tracked, err := tableExists(ctx, db, config.Database, "schema_migrations")
	if err != nil {
		return 0, false, err
	}
	if !tracked {
		baseline, err := detectBaseline(ctx, db, config.Database)
		return uint(baseline), false, err
	}
	var version uint
	var dirty bool
	err = db.QueryRowContext(ctx, "SELECT version, dirty FROM schema_migrations LIMIT 1").Scan(&version, &dirty)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("read migration version: %w", err)
	}
	return version, dirty, nil
}

func run(
	ctx context.Context,
	config appdb.MySQLConfig,
	action func(*migrate.Migrate) error,
) (resultErr error) {
	db, instance, err := open(ctx, config)
	if err != nil {
		return err
	}
	defer func() {
		sourceErr, databaseErr := instance.Close()
		if resultErr == nil && (sourceErr != nil || databaseErr != nil) {
			resultErr = fmt.Errorf("close migration resources: source=%v database=%v", sourceErr, databaseErr)
		}
		_ = db.Close()
	}()

	if err := action(instance); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("apply MySQL migrations: %w", err)
	}
	return nil
}

func open(ctx context.Context, config appdb.MySQLConfig) (*sql.DB, *migrate.Migrate, error) {
	db, err := appdb.OpenSQLMySQL(ctx, config, true)
	if err != nil {
		return nil, nil, err
	}

	baseline, err := detectBaseline(ctx, db, config.Database)
	if err != nil {
		_ = db.Close()
		return nil, nil, err
	}
	sourceDriver, err := iofs.New(migrationFiles, "sql")
	if err != nil {
		_ = db.Close()
		return nil, nil, fmt.Errorf("open embedded migrations: %w", err)
	}
	databaseDriver, err := migratemysql.WithInstance(db, &migratemysql.Config{
		DatabaseName:    config.Database,
		MigrationsTable: "schema_migrations",
	})
	if err != nil {
		_ = db.Close()
		return nil, nil, fmt.Errorf("create MySQL migration driver: %w", err)
	}
	instance, err := migrate.NewWithInstance("iofs", sourceDriver, config.Database, databaseDriver)
	if err != nil {
		_ = databaseDriver.Close()
		return nil, nil, fmt.Errorf("create migration runner: %w", err)
	}
	if baseline > 0 {
		if err := instance.Force(baseline); err != nil {
			_, _ = instance.Close()
			return nil, nil, fmt.Errorf("baseline existing schema at version %d: %w", baseline, err)
		}
	}
	return db, instance, nil
}

// detectBaseline recognizes the two schema shapes that predate versioned
// migrations. A partial shape is rejected instead of guessing at destructive
// DDL. Once schema_migrations exists, golang-migrate owns version tracking.
func detectBaseline(ctx context.Context, db *sql.DB, databaseName string) (int, error) {
	migrationTable, err := tableExists(ctx, db, databaseName, "schema_migrations")
	if err != nil || migrationTable {
		return 0, err
	}

	sessions, err := tableExists(ctx, db, databaseName, "sessions")
	if err != nil {
		return 0, err
	}
	messages, err := tableExists(ctx, db, databaseName, "messages")
	if err != nil {
		return 0, err
	}
	documents, err := tableExists(ctx, db, databaseName, "knowledge_documents")
	if err != nil {
		return 0, err
	}
	users, err := tableExists(ctx, db, databaseName, "users")
	if err != nil {
		return 0, err
	}

	if !sessions && !messages && !documents && !users {
		return 0, nil
	}
	if !sessions || !messages || !documents {
		return 0, ErrIncompatibleUnversionedSchema
	}
	sessionOwner, err := columnExists(ctx, db, databaseName, "sessions", "user_id")
	if err != nil {
		return 0, err
	}
	documentOwner, err := columnExists(ctx, db, databaseName, "knowledge_documents", "user_id")
	if err != nil {
		return 0, err
	}

	switch {
	case !users && !sessionOwner && !documentOwner:
		return legacySchemaVersion, nil
	case users && sessionOwner && documentOwner:
		requiredIndexes := [][2]string{
			{"users", "idx_users_username"},
			{"sessions", "idx_sessions_user_updated"},
			{"knowledge_documents", "idx_documents_user_updated"},
		}
		for _, required := range requiredIndexes {
			exists, err := indexExists(ctx, db, databaseName, required[0], required[1])
			if err != nil {
				return 0, err
			}
			if !exists {
				return 0, ErrIncompatibleUnversionedSchema
			}
		}
		return currentSchemaVersion, nil
	default:
		return 0, ErrIncompatibleUnversionedSchema
	}
}

func indexExists(ctx context.Context, db *sql.DB, databaseName, tableName, indexName string) (bool, error) {
	var count int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.statistics
		WHERE table_schema = ? AND table_name = ? AND index_name = ?`, databaseName, tableName, indexName).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("inspect MySQL index %s.%s: %w", tableName, indexName, err)
	}
	return count > 0, nil
}

func tableExists(ctx context.Context, db *sql.DB, databaseName, tableName string) (bool, error) {
	var count int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.tables
		WHERE table_schema = ? AND table_name = ?`, databaseName, tableName).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("inspect MySQL table %s: %w", tableName, err)
	}
	return count == 1, nil
}

func columnExists(ctx context.Context, db *sql.DB, databaseName, tableName, columnName string) (bool, error) {
	var count int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.columns
		WHERE table_schema = ? AND table_name = ? AND column_name = ?`, databaseName, tableName, columnName).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("inspect MySQL column %s.%s: %w", tableName, columnName, err)
	}
	return count == 1, nil
}
