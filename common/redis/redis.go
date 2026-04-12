package redis

import (
	"context"
	"fmt"
	"time"

	"AgentGo/config"

	"github.com/redis/go-redis/v9"
)

var rdb *redis.Client

func Init(ctx context.Context) error {
	client := redis.NewClient(&redis.Options{
		Addr:     fmt.Sprintf("%s:%d", config.Redis.Host, config.Redis.Port),
		Password: config.Redis.Password,
		DB:       config.Redis.Db,
	})

	if err := client.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("redis连接失败: %w", err)
	}

	rdb = client
	return nil
}

func Set(ctx context.Context, key, value string, expiration time.Duration) error {
	return rdb.Set(ctx, key, value, expiration).Err()
}

func Get(ctx context.Context, key string) (string, error) {
	val, err := rdb.Get(ctx, key).Result()
	if err == redis.Nil {
		return "", nil // key不存在返回空字符串+nil error，语义更清晰
	}
	return val, err
}

func Del(ctx context.Context, keys ...string) error {
	return rdb.Del(ctx, keys...).Err()
}

func Exists(ctx context.Context, key string) (bool, error) {
	n, err := rdb.Exists(ctx, key).Result()
	return n > 0, err
}
