package handlers

import (
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"

	"mimic/internal/models"

	"github.com/gofiber/fiber/v2"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

const (
	loginsPerMinute = 10 // by address
	wrongPasswords  = 5  // by account and address
	wrongCodes      = 10 // by account, only counted after the right password
	loginBlock      = 15 * time.Minute
)

// LoginGuard limits login attempts. A wrong password only counts against the address it came
// from: otherwise anyone could keep a person out by failing on purpose with their name.
type LoginGuard struct {
	proxies []netip.Prefix

	mu      sync.Mutex
	windows map[string]*loginWindow
}

type loginWindow struct {
	count int
	ends  time.Time
}

// NewLoginGuard receives the networks of the reverse proxies, separated by commas. Only they are
// believed about the address of the visitor.
func NewLoginGuard(proxies string) (*LoginGuard, error) {
	g := &LoginGuard{windows: map[string]*loginWindow{}}
	for p := range strings.SplitSeq(proxies, ",") {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(p)
		if err != nil {
			return nil, err
		}
		g.proxies = append(g.proxies, prefix)
	}
	return g, nil
}

// Address identifies the visitor. The last X-Forwarded-For entry is the one written by our own
// proxy; the ones before it come from the visitor and can be invented.
func (g *LoginGuard) Address(c *fiber.Ctx) string {
	peer, ok := netip.AddrFromSlice(c.Context().RemoteIP())
	if !ok {
		return "unknown"
	}
	peer = peer.Unmap()
	for _, p := range g.proxies {
		if !p.Contains(peer) {
			continue
		}
		header := c.Get(fiber.HeaderXForwardedFor)
		last := strings.TrimSpace(header[strings.LastIndexByte(header, ',')+1:])
		if host, _, err := net.SplitHostPort(last); err == nil {
			last = host
		}
		if a, err := netip.ParseAddr(last); err == nil {
			peer = a.Unmap()
		}
		break
	}
	if peer.Is6() {
		// One customer usually has a whole /64.
		prefix, _ := peer.WithZone("").Prefix(64)
		return prefix.String()
	}
	return peer.String()
}

// take counts one attempt and says whether it is within the limit.
func (g *LoginGuard) take(key string, limit int, window time.Duration) bool {
	now := time.Now()
	g.mu.Lock()
	defer g.mu.Unlock()
	w := g.windows[key]
	if w == nil || !now.Before(w.ends) {
		if len(g.windows) > 10_000 {
			for k, old := range g.windows {
				if !now.Before(old.ends) {
					delete(g.windows, k)
				}
			}
		}
		w = &loginWindow{ends: now.Add(window)}
		g.windows[key] = w
	}
	w.count++
	return w.count <= limit
}

func (g *LoginGuard) reset(key string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.windows, key)
}

type loginError struct {
	status        int
	code, message string
}

var (
	errTooMany      = &loginError{fiber.StatusTooManyRequests, "rate_limited", "Muitas tentativas. Aguarde alguns minutos e tente de novo."}
	errCredentials  = &loginError{fiber.StatusUnauthorized, "invalid_credentials", "Usuário ou senha incorretos."}
	errCodeRequired = &loginError{fiber.StatusUnauthorized, "code_required", "Informe o código do aplicativo autenticador."}
	errCode         = &loginError{fiber.StatusUnauthorized, "invalid_code", "Código incorreto ou já usado. Espere o próximo e tente de novo."}
)

// authenticate checks the password and, when the person uses it, the code of the app.
func authenticate(db *gorm.DB, g *LoginGuard, c *fiber.Ctx, username, password, code string) (*models.User, *loginError) {
	username = strings.TrimSpace(username)
	address := g.Address(c)
	if !g.take("address:"+address, loginsPerMinute, time.Minute) {
		return nil, errTooMany
	}
	shown := []rune(username)
	shown = shown[:min(len(shown), 100)]
	key := "password:" + address + ":" + strings.ToLower(string(shown))
	details := "username=" + string(shown) + " address=" + address
	if !g.take(key, wrongPasswords, loginBlock) {
		return nil, errTooMany
	}

	var user models.User
	found := db.Where("username = ?", username).First(&user).Error == nil
	hash := dummyPasswordHash
	if found && user.Password != "" {
		hash = user.Password
	}
	// Always run bcrypt, even for unknown usernames, so response time does not
	// leak whether the username exists.
	matches := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
	if !found || !matches {
		writeAuditLog(db, c, "warning", "auth", "Falha de login", details)
		return nil, errCredentials
	}
	g.reset(key)

	if user.TOTPEnabled {
		if strings.TrimSpace(code) == "" {
			return nil, errCodeRequired
		}
		if failure := checkCode(db, g, &user, code); failure != nil {
			writeAuditLog(db, c, "warning", "auth", "Senha certa, mas código de verificação errado", details)
			return nil, failure
		}
	}
	return &user, nil
}
