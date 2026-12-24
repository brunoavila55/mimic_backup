package alert

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestValidateWebhookURL(t *testing.T) {
	cases := []struct {
		name    string
		url     string
		wantErr bool
	}{
		{"valid https", "https://example.com/hook", false},
		{"missing scheme", "example.com/hook", true},
		{"invalid scheme", "ftp://example.com/hook", true},
		{"loopback IP", "http://127.0.0.1/hook", true},
		{"loopback host", "http://localhost/hook", true},
		{"private IPv4", "http://10.0.0.5/hook", true},
		{"link-local", "http://169.254.169.254/hook", true},
		{"unspecified", "http://0.0.0.0/hook", true},
		{"loopback IPv6", "http://[::1]/hook", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateWebhookURL(tc.url)
			if tc.wantErr && err == nil {
				t.Fatalf("expected error for %q, got nil", tc.url)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("expected no error for %q, got %v", tc.url, err)
			}
		})
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAlertErrorsNeverExposeURLSecrets(t *testing.T) {
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return nil, &url.Error{Op: "POST", URL: r.URL.String(), Err: errors.New("nested secret-token")}
	})
	err := SendTelegram("secret-token", "chat", "message")
	if err == nil || strings.Contains(err.Error(), "secret-token") || strings.Contains(err.Error(), "telegram.org") {
		t.Fatalf("unsafe error: %v", err)
	}
	err = safeDeliveryError(&url.Error{URL: "https://example.com/secret-token?key=hidden", Err: errors.New("hidden")})
	if strings.Contains(err.Error(), "hidden") || strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("unsafe log: %v", err)
	}
}
func TestWebhookNeverFollowsRedirect(t *testing.T) {
	client := webhookClient()
	defer client.CloseIdleConnections()
	calls := 0
	client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 307, Header: http.Header{"Location": []string{"http://127.0.0.1/private"}}, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
	})
	request, _ := http.NewRequest("POST", "https://example.com/hook", strings.NewReader("payload"))
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if calls != 1 || response.StatusCode != 307 {
		t.Fatalf("redirect followed: calls=%d", calls)
	}
}
func TestWebhookDialRejectsPrivateDestination(t *testing.T) {
	for _, address := range []string{"127.0.0.1:80", "10.1.2.3:80", "169.254.169.254:80", "[::1]:80", "[::ffff:127.0.0.1]:80", "0.0.0.0:80"} {
		connection, err := publicDial(context.Background(), "tcp", address)
		if err == nil {
			connection.Close()
			t.Fatalf("private dial accepted: %s", address)
		}
	}
}

func TestTelegramHTML(t *testing.T) {
	got := telegramHTML("*Falha no backup*\n\n*Equipamento:* core_01 <a> *x*")
	if want := "<b>Falha no backup</b>\n\n<b>Equipamento:</b> core_01 &lt;a&gt; *x*"; got != want {
		t.Fatalf("got %q", got)
	}
}
