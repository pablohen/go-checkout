package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/redis/go-redis/v9"
)

const idemKeyPrefix = "idem:checkout:"

type idemRecord struct {
	BodyHash   string `json:"body_hash"`
	StatusCode int    `json:"status_code"`
	Body       []byte `json:"body"`
}

func idempotencyRedisKey(idemKey string) string {
	return idemKeyPrefix + idemKey
}

func hashBody(raw []byte) string {
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:])
}

// TryBegin returns (true, nil) if this request owns the idempotency key, (false, nil) if caller should load existing.
func TryBegin(ctx context.Context, rdb *redis.Client, idemKey, bodyHash string, ttl time.Duration) (bool, error) {
	key := idempotencyRedisKey(idemKey)
	placeholder, err := json.Marshal(idemRecord{
		BodyHash:   bodyHash,
		StatusCode: 0,
		Body:       nil,
	})
	if err != nil {
		return false, err
	}
	ok, err := rdb.SetNX(ctx, key, placeholder, ttl).Result()
	if err != nil {
		return false, err
	}
	return ok, nil
}

func GetRecord(ctx context.Context, rdb *redis.Client, idemKey string) (idemRecord, error) {
	key := idempotencyRedisKey(idemKey)
	s, err := rdb.Get(ctx, key).Result()
	if err != nil {
		return idemRecord{}, err
	}
	var rec idemRecord
	if err := json.Unmarshal([]byte(s), &rec); err != nil {
		return idemRecord{}, err
	}
	return rec, nil
}

func SetResponse(ctx context.Context, rdb *redis.Client, idemKey, bodyHash string, status int, body []byte, ttl time.Duration) error {
	key := idempotencyRedisKey(idemKey)
	rec := idemRecord{BodyHash: bodyHash, StatusCode: status, Body: body}
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	return rdb.Set(ctx, key, b, ttl).Err()
}

func Delete(ctx context.Context, rdb *redis.Client, idemKey string) error {
	return rdb.Del(ctx, idempotencyRedisKey(idemKey)).Err()
}
