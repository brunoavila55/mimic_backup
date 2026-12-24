package handlers

import (
	"strings"
	"time"
)

// Stored values stay in English because the code and the database compare them.
// Only what is shown on the screen is translated.
var labels = map[string]string{
	"administrator": "Administrador",
	"operator":      "Operador",
	"auditor":       "Auditor",
	"viewer":        "Só consulta",
	"success":       "Sucesso",
	"error":         "Erro",
	"warning":       "Aviso",
	"info":          "Informação",
	"pending":       "Pendente",
	"partial":       "Parcial",
	"never":         "Nunca",
	"exported":      "Enviado",
	"unavailable":   "Sem backup",
	"auth":          "Acesso",
	"alert":         "Alerta",
	"backup":        "Backup",
	"credential":    "Credencial",
	"export":        "Envio",
	"network":       "Rede",
	"node":          "Equipamento",
	"routine":       "Rotina",
	"sftp":          "SFTP",
	"system":        "Sistema",
	"user":          "Usuário",
}

// Label returns the text shown to the user for a stored value, or the value itself.
func Label(value string) string {
	if label, ok := labels[strings.ToLower(value)]; ok {
		return label
	}
	return value
}

var weekdays = [...]string{"dom", "seg", "ter", "qua", "qui", "sex", "sáb"}

func weekdayLabel(day time.Time) string { return weekdays[day.Weekday()] }
