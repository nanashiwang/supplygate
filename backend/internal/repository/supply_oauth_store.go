package repository

import (
	"context"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
)

type supplyOAuthStore struct {
	client *redis.Client
}

func NewSupplyOAuthStore(client *redis.Client) service.SupplyOAuthStore {
	return &supplyOAuthStore{client: client}
}

func (r *supplyOAuthStore) CreateTicket(ctx context.Context, key, encrypted string, ttl time.Duration) (bool, error) {
	return r.client.SetNX(ctx, key, encrypted, ttl).Result()
}

func (r *supplyOAuthStore) ReadTicket(ctx context.Context, key string, consume bool) (string, error) {
	read := r.client.Get
	if consume {
		read = r.client.GetDel
	}
	value, err := read(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return "", nil
	}
	return value, err
}
