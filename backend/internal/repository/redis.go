package repository

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/sirupsen/logrus"

	"inventory/backend/internal/config"
)

type UniversalClient struct {
	redis.UniversalClient
}

var RedisClient *UniversalClient
var ctx = context.Background()

// InitRedis initializes the Redis client using either Cluster or Single Node.
func InitRedis(cfg *config.Config) {
	var client redis.UniversalClient

	if cfg.RedisAddr != "" {
		logrus.Infof("Initializing Single Node Redis Client at %s", cfg.RedisAddr)
		client = redis.NewClient(&redis.Options{
			Addr:         cfg.RedisAddr,
			Password:     cfg.RedisPassword,
			DialTimeout:  5 * time.Second,
			ReadTimeout:  3 * time.Second,
			WriteTimeout: 3 * time.Second,
			PoolSize:     200,
			MinIdleConns: 20,
			PoolTimeout:  3 * time.Second,
		})
	} else {
		logrus.Infof("Initializing Redis Cluster Client at %v", cfg.RedisClusterAddrs)
		client = redis.NewClusterClient(&redis.ClusterOptions{
			Addrs:        cfg.RedisClusterAddrs,
			Password:     cfg.RedisPassword,
			DialTimeout:  5 * time.Second,
			ReadTimeout:  3 * time.Second,
			WriteTimeout: 3 * time.Second,
			PoolSize:     200,
			MinIdleConns: 20,
			PoolTimeout:  3 * time.Second,
		})
	}

	_, err := client.Ping(ctx).Result()
	if err != nil {
		logrus.Fatalf("Could not connect to Redis: %v", err)
	}

	logrus.Info("Connected to Redis successfully!")
	RedisClient = &UniversalClient{client}
}

// CloseRedis closes the Redis client connection.
func CloseRedis() {
	if RedisClient != nil && RedisClient.UniversalClient != nil {
		if err := RedisClient.UniversalClient.Close(); err != nil {
			logrus.Errorf("Error closing Redis client: %v", err)
		}
		logrus.Info("Redis connection closed")
	}
}

// GetClient returns the underlying Redis client for direct usage.
func GetClient() redis.UniversalClient {
	if RedisClient == nil {
		return nil
	}
	return RedisClient.UniversalClient
}

// SetCache sets a key-value pair in Redis with an expiration.
func SetCache(key string, value interface{}, expiration time.Duration) error {
	if RedisClient == nil || RedisClient.UniversalClient == nil {
		return nil
	}
	return RedisClient.UniversalClient.Set(ctx, key, value, expiration).Err()
}

// GetCache gets a value from Redis.
func GetCache(key string) (string, error) {
	if RedisClient == nil || RedisClient.UniversalClient == nil {
		return "", nil
	}
	val, err := RedisClient.UniversalClient.Get(ctx, key).Result()
	if err == redis.Nil {
		return "", nil // Key does not exist
	} else if err != nil {
		logrus.Errorf("Failed to get cache for key %s: %v", key, err)
		return "", err
	}
	return val, nil
}

// DeleteCache deletes a key from Redis.
func DeleteCache(key string) error {
	if RedisClient == nil || RedisClient.UniversalClient == nil {
		return nil
	}
	return RedisClient.UniversalClient.Del(ctx, key).Err()
}

// DeleteCachePattern deletes all keys matching a pattern from Redis.
func DeleteCachePattern(pattern string) error {
	if RedisClient == nil || RedisClient.UniversalClient == nil {
		return nil
	}
	logrus.Infof("Attempting to delete keys matching pattern: %s", pattern)
	iter := RedisClient.UniversalClient.Scan(ctx, 0, pattern, 1000).Iterator()
	deletedCount := 0
	for iter.Next(ctx) {
		key := iter.Val()
		if err := RedisClient.UniversalClient.Del(ctx, key).Err(); err != nil {
			logrus.Errorf("Failed to delete key %s: %v", key, err)
			return err
		}
		deletedCount++
		logrus.Infof("Deleted cache key: %s", key)
	}
	if err := iter.Err(); err != nil {
		logrus.Errorf("Error during scan for pattern %s: %v", pattern, err)
		return err
	}
	logrus.Infof("Finished deleting pattern %s. Total keys deleted: %d", pattern, deletedCount)
	return nil
}
