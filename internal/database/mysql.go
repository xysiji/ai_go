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
	driverConfig := drivermysql.Config{
		User:      config.User,
		Passwd:    config.Password,
		Net:       "tcp",
		Addr:      net.JoinHostPort(config.Host, strconv.Itoa(config.Port)),
		DBName:    config.Database,
		Collation: "utf8mb4_0900_ai_ci",
		ParseTime: true,
		Loc:       time.UTC,
		Timeout:   config.ConnectTimeout,
		Params: map[string]string{
			"charset":   "utf8mb4",
			"time_zone": "'+00:00'",
		},
	}
	dsn := driverConfig.FormatDSN()

	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{
		NowFunc: func() time.Time { return time.Now().UTC() },
		Logger:  logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, nil, fmt.Errorf("open MySQL: %w", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, nil, fmt.Errorf("get MySQL connection pool: %w", err)
	}
	sqlDB.SetMaxOpenConns(config.MaxOpenConns)
	sqlDB.SetMaxIdleConns(config.MaxIdleConns)
	sqlDB.SetConnMaxLifetime(config.ConnMaxLifetime)

	pingCtx, cancel := context.WithTimeout(ctx, config.ConnectTimeout)
	defer cancel()
	if err := sqlDB.PingContext(pingCtx); err != nil {
		_ = sqlDB.Close()
		return nil, nil, fmt.Errorf("ping MySQL: %w", err)
	}

	return db, sqlDB, nil
}
