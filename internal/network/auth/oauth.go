package auth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"mimic/internal/network/store"
)

// Lifetimes of the web connections. A refresh token is renewed on every use, so only idle ones expire.
const (
	AccessTTL       = time.Hour
	refreshTTL      = 180 * 24 * time.Hour
	codeTTL         = 2 * time.Minute
	rotationGrace   = 2 * time.Minute // a client may repeat a refresh whose answer was lost
	maxClientsAHour = 60
)

// OAuthError has the error codes of RFC 6749 and RFC 7591.
type OAuthError struct{ Code, Description string }

func (e *OAuthError) Error() string { return e.Code + ": " + e.Description }

func oauthErr(code, description string) error { return &OAuthError{code, description} }

// ErrTooManyClients limits the open registration endpoint.
var ErrTooManyClients = errors.New("too many client registrations")

// Only the published callback addresses of these three services can receive a code.
// Registration is open by design, so this list is what stops a stranger's site from asking for access.
var callbacks = map[string]*regexp.Regexp{
	"claude":  regexp.MustCompile(`^https://claude\.(ai|com)/api/mcp/auth_callback$`),
	"chatgpt": regexp.MustCompile(`^https://chatgpt\.com/(connector_platform_oauth_redirect|connector/oauth/[A-Za-z0-9_-]+)$`),
	"gemini":  regexp.MustCompile(`^https://oauth-redirect(-sandbox|-test)?\.googleusercontent\.com/[ar]/[A-Za-z0-9_.-]+$`),
}

func providerOf(uris []string) string {
	for name, re := range callbacks {
		if len(uris) > 0 && !slices.ContainsFunc(uris, func(u string) bool { return !re.MatchString(u) }) {
			return name
		}
	}
	return ""
}

// OAuthClient is a new registration. Secret is empty for public clients.
type OAuthClient struct{ ID, Secret, AuthMethod string }

// RegisterClient stores an AI app that wants to connect.
func (s *Service) RegisterClient(ctx context.Context, uris []string, method string) (OAuthClient, error) {
	provider := providerOf(uris)
	if provider == "" || len(uris) > 20 {
		return OAuthClient{}, oauthErr("invalid_redirect_uri", "only claude.ai, ChatGPT and Gemini can connect")
	}
	if method == "" {
		method = "client_secret_basic" // default of RFC 7591
	}
	if method != "none" && method != "client_secret_basic" && method != "client_secret_post" {
		return OAuthClient{}, oauthErr("invalid_client_metadata", "unsupported token_endpoint_auth_method")
	}
	n, err := s.q.CountRecentOAuthClients(ctx)
	if err != nil {
		return OAuthClient{}, fmt.Errorf("count oauth clients: %w", err)
	}
	if n >= maxClientsAHour {
		return OAuthClient{}, ErrTooManyClients
	}
	c := OAuthClient{ID: randomToken(), AuthMethod: method}
	var hash []byte
	if method != "none" {
		c.Secret = randomToken()
		hash = s.hash(c.Secret)
	}
	err = s.q.CreateOAuthClient(ctx, store.CreateOAuthClientParams{ID: c.ID, Provider: provider, RedirectUris: uris, AuthMethod: method, SecretHash: hash})
	if err != nil {
		return OAuthClient{}, fmt.Errorf("create oauth client: %w", err)
	}
	return c, nil
}

// OAuthClientFor returns the client when the callback is one it registered.
func (s *Service) OAuthClientFor(ctx context.Context, id, redirectURI string) (store.OauthClient, error) {
	c, err := s.q.GetOAuthClient(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !slices.Contains(c.RedirectUris, redirectURI)) {
		return store.OauthClient{}, oauthErr("invalid_client", "unknown client or redirect_uri")
	}
	if err != nil {
		return store.OauthClient{}, fmt.Errorf("get oauth client: %w", err)
	}
	return c, nil
}

// Authorization is what the user approved.
type Authorization struct {
	ClientID, RedirectURI, Challenge, Scope, Name string
	UserID                                        int64
}

// ValidChallenge checks the format of a S256 PKCE challenge.
func ValidChallenge(c string) bool {
	b, err := base64.RawURLEncoding.DecodeString(c)
	return err == nil && len(b) == sha256.Size
}

// AuthorizeClient returns the code sent back to the AI app.
func (s *Service) AuthorizeClient(ctx context.Context, a Authorization) (string, error) {
	code := randomToken()
	err := s.q.CreateOAuthCode(ctx, store.CreateOAuthCodeParams{
		CodeHash: s.hash(code), ClientID: a.ClientID, UserID: a.UserID, RedirectUri: a.RedirectURI,
		Challenge: a.Challenge, Scope: a.Scope, Name: a.Name, ExpiresAt: time.Now().Add(codeTTL),
	})
	if err != nil {
		return "", fmt.Errorf("create oauth code: %w", err)
	}
	return code, nil
}

// CheckClient authenticates a client at the token endpoint.
func (s *Service) CheckClient(ctx context.Context, id, secret string) (store.OauthClient, error) {
	c, err := s.q.GetOAuthClient(ctx, id)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return store.OauthClient{}, fmt.Errorf("get oauth client: %w", err)
	}
	if err != nil || (c.AuthMethod != "none" && subtle.ConstantTimeCompare(c.SecretHash, s.hash(secret)) != 1) {
		return store.OauthClient{}, oauthErr("invalid_client", "unknown client or wrong secret")
	}
	return c, nil
}

// OAuthTokens is the answer of the token endpoint. Refresh is empty when the client keeps the one it has.
type OAuthTokens struct{ Access, Refresh, Scope string }

func (s *Service) issue(ctx context.Context, q *store.Queries, connection int64, kind string, ttl time.Duration) (string, error) {
	value := MCPTokenPrefix + randomToken()
	err := q.CreateOAuthToken(ctx, store.CreateOAuthTokenParams{Hash: s.hash(value), TokenID: connection, Kind: kind, ExpiresAt: time.Now().Add(ttl)})
	if err != nil {
		return "", fmt.Errorf("create oauth token: %w", err)
	}
	return value, nil
}

// ExchangeCode turns an approved code into a connection.
func (s *Service) ExchangeCode(ctx context.Context, c store.OauthClient, code, redirectURI, verifier string) (OAuthTokens, error) {
	invalid := oauthErr("invalid_grant", "code is invalid, expired or already used")
	a, err := s.q.TakeOAuthCode(ctx, s.hash(code))
	if errors.Is(err, pgx.ErrNoRows) {
		return OAuthTokens{}, invalid
	}
	if err != nil {
		return OAuthTokens{}, fmt.Errorf("take oauth code: %w", err)
	}
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	if a.ClientID != c.ID || a.RedirectUri != redirectURI || time.Now().After(a.ExpiresAt) ||
		subtle.ConstantTimeCompare([]byte(challenge), []byte(a.Challenge)) != 1 {
		return OAuthTokens{}, invalid
	}
	out := OAuthTokens{Scope: a.Scope}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.ReplaceOAuthConnections(ctx, store.ReplaceOAuthConnectionsParams{ClientID: &c.ID, CreatedBy: a.UserID}); err != nil {
			return fmt.Errorf("replace oauth connections: %w", err)
		}
		id, err := q.CreateOAuthConnection(ctx, store.CreateOAuthConnectionParams{Name: a.Name, Scope: a.Scope, ClientID: &c.ID, ID: a.UserID})
		if errors.Is(err, pgx.ErrNoRows) {
			return invalid
		}
		if err != nil {
			return fmt.Errorf("create oauth connection: %w", err)
		}
		if out.Access, err = s.issue(ctx, q, id, "access", AccessTTL); err != nil {
			return err
		}
		out.Refresh, err = s.issue(ctx, q, id, "refresh", refreshTTL)
		return err
	})
	return out, err
}

// Refresh renews the access of a connection.
//
// Public clients get a new refresh token every time, and using a replaced one closes the
// connection. Google keeps the first refresh token forever, so Gemini never rotates.
func (s *Service) Refresh(ctx context.Context, c store.OauthClient, refresh string) (OAuthTokens, error) {
	invalid := oauthErr("invalid_grant", "refresh token is invalid, expired or revoked")
	hash := s.hash(refresh)
	var out OAuthTokens
	replayed := false
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		t, err := q.GetOAuthRefresh(ctx, hash)
		if errors.Is(err, pgx.ErrNoRows) {
			return invalid
		}
		if err != nil {
			return fmt.Errorf("get oauth refresh: %w", err)
		}
		if t.ClientID == nil || *t.ClientID != c.ID || time.Now().After(t.ExpiresAt) {
			return invalid
		}
		if t.RotatedAt != nil && time.Since(*t.RotatedAt) > rotationGrace {
			replayed = true
			return invalid
		}
		out.Scope = t.Scope
		if out.Access, err = s.issue(ctx, q, t.TokenID, "access", AccessTTL); err != nil {
			return err
		}
		if c.AuthMethod != "none" || c.Provider == "gemini" {
			return q.ExtendOAuthRefresh(ctx, store.ExtendOAuthRefreshParams{Hash: hash, ExpiresAt: time.Now().Add(refreshTTL)})
		}
		if err := q.RotateOAuthRefresh(ctx, hash); err != nil {
			return fmt.Errorf("rotate oauth refresh: %w", err)
		}
		out.Refresh, err = s.issue(ctx, q, t.TokenID, "refresh", refreshTTL)
		return err
	})
	if replayed {
		if err := s.RevokeOAuth(ctx, c, refresh); err != nil {
			return OAuthTokens{}, err
		}
	}
	return out, err
}

// RevokeOAuth closes the connection that owns the token. Unknown tokens are ignored.
func (s *Service) RevokeOAuth(ctx context.Context, c store.OauthClient, token string) error {
	if err := s.q.RevokeOAuthConnection(ctx, store.RevokeOAuthConnectionParams{Hash: s.hash(token), ClientID: &c.ID}); err != nil {
		return fmt.Errorf("revoke oauth connection: %w", err)
	}
	return nil
}

// CleanOAuth removes what expired.
func (s *Service) CleanOAuth(ctx context.Context) error {
	return errors.Join(s.q.CleanOAuthCodes(ctx), s.q.CleanOAuthTokens(ctx), s.q.CleanOAuthClients(ctx))
}
