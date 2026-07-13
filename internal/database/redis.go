package database

import (
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

type RedisConfig struct {
	Host           string
	Port           int
	Password       string
	DB             int
	ConnectTimeout time.Duration
	PoolSize       int
}

func NewRedis(config RedisConfig) (*redis.Client, error) {
	if config.Host == "" || config.Port < 1 || config.Port > 65535 {
		return nil, fmt.Errorf("valid Redis address is required")
	}
	if config.Password == "" {
		return nil, fmt.Errorf("Redis password is required")
	}
	if config.DB < 0 || config.PoolSize <= 0 || config.ConnectTimeout <= 0 {
		return nil, fmt.Errorf("invalid Redis client configuration")
	}
	return redis.NewClient(&redis.Options{
		Addr:         net.JoinHostPort(config.Host, strconv.Itoa(config.Port)),
		Password:     config.Password,
		DB:           config.DB,
		DialTimeout:  config.ConnectTimeout,
		ReadTimeout:  config.ConnectTimeout,
		WriteTimeout: config.ConnectTimeout,
		PoolSize:     config.PoolSize,
	}), nil
}
