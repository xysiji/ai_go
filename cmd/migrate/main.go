package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"ai_go/internal/config"
	"ai_go/internal/database"
	"ai_go/internal/database/mysqlmigration"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.LoadMySQLConfig()
	if err != nil {
		return fmt.Errorf("load MySQL config: %w", err)
	}
	databaseConfig := database.MySQLConfig{
		Host: cfg.Host, Port: cfg.Port, Database: cfg.Database, User: cfg.User, Password: cfg.Password,
		ConnectTimeout: cfg.ConnectTimeout, MaxOpenConns: cfg.MaxOpenConns,
		MaxIdleConns: cfg.MaxIdleConns, ConnMaxLifetime: cfg.ConnMaxLifetime,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	command := "up"
	if len(os.Args) > 1 {
		command = os.Args[1]
	}
	switch command {
	case "up":
		if err := mysqlmigration.Up(ctx, databaseConfig); err != nil {
			return err
		}
		fmt.Println("MySQL schema is up to date.")
	case "down":
		steps := 1
		if len(os.Args) > 2 {
			steps, err = strconv.Atoi(os.Args[2])
			if err != nil || steps <= 0 {
				return fmt.Errorf("down steps must be a positive integer")
			}
		}
		if err := mysqlmigration.Steps(ctx, databaseConfig, -steps); err != nil {
			return err
		}
		fmt.Printf("Rolled back %d migration(s).\n", steps)
	case "version":
		version, dirty, err := mysqlmigration.Version(ctx, databaseConfig)
		if err != nil {
			return err
		}
		fmt.Printf("version=%d dirty=%t\n", version, dirty)
	default:
		return fmt.Errorf("usage: migrate [up|down [steps]|version]")
	}
	return nil
}
