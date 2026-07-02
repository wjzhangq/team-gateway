package store

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"

	"team-gateway/internal/config"
)

// ErrSessionStoreDown indicates Redis is unreachable. Callers MUST treat this
// as fail-closed (return 503, never 401) per decision D10.
var ErrSessionStoreDown = errors.New("session store unreachable")

// ErrSessionNotFound indicates a valid store returned no such session.
var ErrSessionNotFound = errors.New("session not found")

// Session is the server-side session state kept in Redis. The cookie carries
// only the opaque id; all state lives here so logout/kick is immediate.
type Session struct {
	Sub           string `json:"sub"`
	Email         string `json:"email,omitempty"`
	Name          string `json:"name,omitempty"`
	IDP           string `json:"idp,omitempty"`
	PlatformAdmin bool   `json:"platform_admin,omitempty"`
}

// Sessions is a Redis-backed session store.
type Sessions struct {
	rdb *redis.Client
	ttl time.Duration
}

// OpenSessions dials Redis and verifies connectivity (fail-fast, D10).
func OpenSessions(ctx context.Context, cfg config.Redis, ttl time.Duration) (*Sessions, error) {
	rdb := redis.NewClient(&redis.Options{
		Addr:     cfg.Addr,
		Password: cfg.Password,
		DB:       cfg.DB,
	})
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := rdb.Ping(pingCtx).Err(); err != nil {
		_ = rdb.Close()
		return nil, fmt.Errorf("redis unreachable at %s: %w", cfg.Addr, err)
	}
	return &Sessions{rdb: rdb, ttl: ttl}, nil
}

// Ping checks liveness for health checks.
func (s *Sessions) Ping(ctx context.Context) error { return s.rdb.Ping(ctx).Err() }

// Close releases the client.
func (s *Sessions) Close() error { return s.rdb.Close() }

func key(id string) string { return "sess:" + id }

// Create stores a new session and returns its opaque id.
func (s *Sessions) Create(ctx context.Context, sess *Session) (string, error) {
	id, err := newID()
	if err != nil {
		return "", err
	}
	blob, err := json.Marshal(sess)
	if err != nil {
		return "", err
	}
	if err := s.rdb.Set(ctx, key(id), blob, s.ttl).Err(); err != nil {
		return "", fmt.Errorf("%w: %v", ErrSessionStoreDown, err)
	}
	return id, nil
}

// Get loads a session. It distinguishes "store down" (fail-closed → 503) from
// "no such session" (unauthenticated → login/401).
func (s *Sessions) Get(ctx context.Context, id string) (*Session, error) {
	blob, err := s.rdb.Get(ctx, key(id)).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, ErrSessionNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSessionStoreDown, err)
	}
	var sess Session
	if err := json.Unmarshal(blob, &sess); err != nil {
		return nil, ErrSessionNotFound
	}
	return &sess, nil
}

// Delete invalidates a session (logout).
func (s *Sessions) Delete(ctx context.Context, id string) error {
	if err := s.rdb.Del(ctx, key(id)).Err(); err != nil {
		return fmt.Errorf("%w: %v", ErrSessionStoreDown, err)
	}
	return nil
}

func newID() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
