package alert

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log"
	"net"
	"net/http"
	neturl "net/url"
	"regexp"
	"time"

	"gorm.io/gorm"
	"mimic/internal/models"
	"mimic/pkg/crypto"
)

type WebhookPayload struct {
	Text string `json:"text"`
}

var dispatchSlots = make(chan struct{}, 20)

func Dispatch(db *gorm.DB, rule models.AlertRule, message string) {
	if !rule.Enabled {
		return
	}

	select {
	case dispatchSlots <- struct{}{}:
	default:
		msg := fmt.Sprintf("Alert queue is full; skipped dispatch via %s", rule.Provider)
		log.Printf("[Alert] %s", msg)
		if db != nil {
			db.Create(&models.SystemLog{Level: "error", Category: "system", Message: msg})
		}
		return
	}

	go func() { // Async dispatch to avoid blocking the scheduler
		defer func() {
			<-dispatchSlots
			if recovered := recover(); recovered != nil {
				log.Printf("[Alert] Recovered from dispatch panic: %v", recovered)
			}
		}()
		var err error
		if rule.Provider == "webhook" && rule.WebhookURL != "" {
			url, decErr := crypto.Decrypt(rule.WebhookURL)
			if decErr != nil {
				log.Printf("[Alert] Failed to decrypt Webhook URL: %v", decErr)
				return
			}
			err = SendWebhook(url, message)
		} else if rule.Provider == "telegram" && rule.TelegramToken != "" && rule.TelegramChatID != "" {
			token, decErr1 := crypto.Decrypt(rule.TelegramToken)
			chatID, decErr2 := crypto.Decrypt(rule.TelegramChatID)

			if decErr1 != nil || decErr2 != nil {
				log.Printf("[Alert] Failed to decrypt Telegram credentials")
				return
			}
			err = SendTelegram(token, chatID, message)
		} else {
			log.Printf("[Alert] Enabled but invalid provider config. Provider=%s", rule.Provider)
			return
		}

		if err != nil {
			msg := fmt.Sprintf("Failed to dispatch alert via %s: %v", rule.Provider, safeDeliveryError(err))
			log.Printf("[Alert] %s", msg)
			if db != nil {
				db.Create(&models.SystemLog{Level: "error", Category: "system", Message: msg})
			}
		} else {
			msg := fmt.Sprintf("Successfully dispatched alert via %s", rule.Provider)
			log.Printf("[Alert] %s", msg)
			if db != nil {
				db.Create(&models.SystemLog{Level: "info", Category: "system", Message: msg})
			}
		}
	}()
}

// ValidateWebhookURL rejects malformed URLs, non-HTTP(S) schemes, and hosts that
// resolve to loopback, link-local, or private network addresses. This prevents
// the webhook feature from being used to reach internal services (SSRF).
func ValidateWebhookURL(rawURL string) error {
	parsed, err := neturl.ParseRequestURI(rawURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return fmt.Errorf("informe uma URL de webhook válida")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("a URL do webhook precisa começar com http:// ou https://")
	}
	if isBlockedWebhookHost(parsed.Host) {
		return fmt.Errorf("a URL do webhook não pode apontar para a rede interna")
	}
	return nil
}

func isBlockedWebhookHost(host string) bool {
	hostname := host
	if h, _, err := net.SplitHostPort(host); err == nil {
		hostname = h
	}
	hostname = trimHostBrackets(hostname)

	ips, err := net.LookupIP(hostname)
	if err != nil || len(ips) == 0 {
		// Unable to resolve: fail safe and block rather than risk an internal target.
		return true
	}
	for _, ip := range ips {
		if blockedIP(ip) {
			return true
		}
	}
	return false
}

// trimHostBrackets strips the surrounding [] from an IPv6 literal host, if present.
func trimHostBrackets(host string) string {
	if len(host) >= 2 && host[0] == '[' && host[len(host)-1] == ']' {
		return host[1 : len(host)-1]
	}
	return host
}

func SendWebhook(url string, message string) error {
	if err := ValidateWebhookURL(url); err != nil {
		return err
	}

	payload := WebhookPayload{Text: message}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	req, err := http.NewRequest("POST", url, bytes.NewBuffer(body))
	if err != nil {
		return errors.New("destino de alerta inválido")
	}
	req.Header.Set("Content-Type", "application/json")

	client := webhookClient()
	defer client.CloseIdleConnections()
	resp, err := client.Do(req)
	if err != nil {
		return safeDeliveryError(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return fmt.Errorf("o webhook respondeu com o código %d", resp.StatusCode)
	}

	return nil
}

var boldLabel = regexp.MustCompile(`(?m)^\*([^*\n]+)\*`)

// telegramHTML keeps the bold labels that start a line and escapes the rest. In
// Markdown mode a name such as core_01 made Telegram refuse the whole message.
func telegramHTML(message string) string {
	return boldLabel.ReplaceAllString(html.EscapeString(message), "<b>$1</b>")
}

func SendTelegram(token string, chatID string, message string) error {
	url := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", token)

	payload := map[string]string{
		"chat_id":    chatID,
		"text":       telegramHTML(message),
		"parse_mode": "HTML",
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	req, err := http.NewRequest("POST", url, bytes.NewBuffer(body))
	if err != nil {
		return errors.New("destino de alerta inválido")
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: noRedirect}
	resp, err := client.Do(req)
	if err != nil {
		return safeDeliveryError(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return fmt.Errorf("o Telegram respondeu com o código %d", resp.StatusCode)
	}

	return nil
}

// Never format a transport error: URL errors (and their nested causes) may
// contain credentials in URL paths or query strings.
func safeDeliveryError(err error) error {
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		return errors.New("o envio do alerta demorou demais")
	}
	return errors.New("o envio do alerta falhou")
}

func blockedIP(ip net.IP) bool {
	return !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast()
}

func noRedirect(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }

// Check the exact address passed to the socket, not an earlier DNS answer.
func publicDial(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, errors.New("endereço de webhook inválido")
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		return nil, errors.New("destino do webhook indisponível")
	}
	for _, ip := range ips {
		if blockedIP(ip.IP) {
			return nil, errors.New("o destino do webhook não é público")
		}
	}
	var lastErr error
	for _, ip := range ips {
		conn, err := (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort(ip.IP.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func webhookClient() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	// Environment proxies could resolve the original hostname outside our guard.
	transport.Proxy = nil
	transport.DialContext = publicDial
	return &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: noRedirect}
}
