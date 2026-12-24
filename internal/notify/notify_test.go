package notify

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
)

func TestHeaderIsASCIIAndKeepsTheMessage(t *testing.T) {
	const message = "Não foi possível: \"sessão\" 🚧"
	app := fiber.New()
	app.Get("/", func(c *fiber.Ctx) error {
		Set(c, message, "error", "refresh")
		return nil
	})
	resp, err := app.Test(httptest.NewRequest("GET", "/", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	header := resp.Header.Get(Header)
	for _, b := range []byte(header) {
		if b >= 0x80 {
			t.Fatalf("header is not ASCII: %s", header)
		}
	}
	var got map[string]map[string]string
	if err := json.Unmarshal([]byte(header), &got); err != nil {
		t.Fatal(err)
	}
	if got["showNotification"]["message"] != message || got["showNotification"]["type"] != "error" {
		t.Errorf("got %v", got)
	}
	if _, ok := got["refresh"]; !ok {
		t.Error("event missing")
	}
}
