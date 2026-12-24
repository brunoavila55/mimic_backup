// Package auth issues and validates the credentials of AI connections.
// People log in through Mimic itself.
package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"mimic/internal/network/store"
)

// MCPTokenPrefix makes leaked tokens easy to spot.
const MCPTokenPrefix = "mimic_"

// ErrInvalidToken covers unknown, expired and revoked tokens.
var ErrInvalidToken = errors.New("token inválido ou revogado")

// Service issues and validates credentials.
type Service struct {
	db     *pgxpool.Pool
	q      *store.Queries
	secret []byte
}

// NewService creates a Service. secret keys the hashes of stored tokens.
func NewService(db *pgxpool.Pool, secret []byte) *Service {
	return &Service{db: db, q: store.New(db), secret: secret}
}

func (s *Service) hash(token string) []byte {
	m := hmac.New(sha256.New, s.secret)
	m.Write([]byte(token))
	return m.Sum(nil)
}

func randomToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// CreateMCPToken stores a new token and returns its value, which is not recoverable later.
func (s *Service) CreateMCPToken(ctx context.Context, userID int64, name, scope string) (store.McpToken, string, error) {
	value := MCPTokenPrefix + randomToken()
	t, err := s.q.CreateMCPToken(ctx, store.CreateMCPTokenParams{
		Name: strings.TrimSpace(name), TokenHash: s.hash(value), Scope: scope, CreatedBy: userID,
	})
	if err != nil {
		return store.McpToken{}, "", fmt.Errorf("create mcp token: %w", err)
	}
	return t, value, nil
}

// MCPToken validates a bearer token and records its use.
func (s *Service) MCPToken(ctx context.Context, value string) (store.UseMCPTokenRow, error) {
	if !strings.HasPrefix(value, MCPTokenPrefix) {
		return store.UseMCPTokenRow{}, ErrInvalidToken
	}
	t, err := s.q.UseMCPToken(ctx, s.hash(value))
	if errors.Is(err, pgx.ErrNoRows) {
		return store.UseMCPTokenRow{}, ErrInvalidToken
	}
	if err != nil {
		return store.UseMCPTokenRow{}, fmt.Errorf("use mcp token: %w", err)
	}
	return t, nil
}
