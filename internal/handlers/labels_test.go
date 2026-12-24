package handlers

import "testing"

func TestLabel(t *testing.T) {
	for value, want := range map[string]string{
		"Administrator": "Administrador", "success": "Sucesso", "exported": "Enviado", "something-new": "something-new", "": "",
	} {
		if got := Label(value); got != want {
			t.Errorf("Label(%q) = %q, want %q", value, got, want)
		}
	}
}
