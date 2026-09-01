// Package database creates infrastructure database connections.
package database

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"strconv"
	"time"

	drivermysql "github.com/go-sql-driver/mysql"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type MySQLConfig struct {
	Host            string
	Port            int
	Database        string
	User            string
	Password        string
	ConnectTimeout  time.Duration
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
}

func OpenMySQL(ctx context.Context, config MySQLConfig) (*gorm.DB, *sql.DB, error) {
	sqlDB, err := OpenSQLMySQL(ctx, config, false)
	if err != nil {
		return nil, nil, err
	}

	db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB}), &gorm.Config{
		NowFunc: func() time.Time { return time.Now().UTC() },
		Logger:  logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		_ = sqlDB.Close()
		return nil, nil, fmt.Errorf("open MySQL with GORM: %w", err)
	}

	return db, sqlDB, nil
}

// OpenSQLMySQL opens a checked database/sql pool. Multi-statements are kept
// disabled for the application and enabled only on the short-lived migration
// connection.
func OpenSQLMySQL(ctx context.Context, config MySQLConfig, multiStatements bool) (*sql.DB, error) {
	driverConfig := drivermysql.Config{
		User:            config.User,
		Passwd:          config.Password,
		Net:             "tcp",
		Addr:            net.JoinHostPort(config.Host, strconv.Itoa(config.Port)),
		DBName:          config.Database,
		Collation:       "utf8mb4_0900_ai_ci",
		ParseTime:       true,
		Loc:             time.UTC,
		Timeout:         config.ConnectTimeout,
		MultiStatements: multiStatements,
		Params: map[string]string{
			"charset":   "utf8mb4",
			"time_zone": "'+00:00'",
		},
	}
	dsn := driverConfig.FormatDSN()

	sqlDB, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, fmt.Errorf("open MySQL: %w", err)
	}
	sqlDB.SetMaxOpenConns(config.MaxOpenConns)
	sqlDB.SetMaxIdleConns(config.MaxIdleConns)
	sqlDB.SetConnMaxLifetime(config.ConnMaxLifetime)

	pingCtx, cancel := context.WithTimeout(ctx, config.ConnectTimeout)
	defer cancel()
	if err := sqlDB.PingContext(pingCtx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("ping MySQL: %w", err)
	}

	return sqlDB, nil
}
