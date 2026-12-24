// Package notify writes the header that shows a message on the screen after an action.
package notify

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/gofiber/fiber/v2"
)

// Header is read by HTMX and by the React client.
const Header = "HX-Trigger"

// Set asks the screen to show a message. The kind is success, error, warning or info.
// The events are extra names dispatched to the page.
func Set(c *fiber.Ctx, message, kind string, events ...string) {
	trigger := fiber.Map{"showNotification": fiber.Map{"message": message, "type": kind}}
	for _, event := range events {
		trigger[event] = fiber.Map{}
	}
	payload, err := json.Marshal(trigger)
	if err != nil {
		return
	}
	c.Set(Header, ascii(string(payload)))
}

// ascii escapes accents as JSON does. Browsers read headers as Latin-1, which would garble them.
func ascii(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r < 0x80:
			b.WriteRune(r)
		case r > 0xFFFF:
			r -= 0x10000
			fmt.Fprintf(&b, `\u%04x\u%04x`, 0xD800+(r>>10), 0xDC00+(r&0x3FF))
		default:
			fmt.Fprintf(&b, `\u%04x`, r)
		}
	}
	return b.String()
}
