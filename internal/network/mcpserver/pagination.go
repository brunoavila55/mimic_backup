package mcpserver

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
)

const maxReply = 28000
const invalidCursor = advice("Cursor inválido. Repita os mesmos parâmetros ou reinicie sem cursor.")

// Bind each continuation to the authenticated token, tool and original filters.
// A fabricated byte offset must never count an unread line as delivered.
func (s *server) cursorKey(id int64, name string, args json.RawMessage) []byte {
	filters := map[string]json.RawMessage{}
	_ = json.Unmarshal(args, &filters)
	delete(filters, "cursor")
	if name == "proximo_da_fila" {
		delete(filters, "leitura_id")
	}
	h := hmac.New(sha256.New, s.key[:])
	_, _ = fmt.Fprintln(h, id, name)
	_ = json.NewEncoder(h).Encode(filters)
	return h.Sum(nil)
}

type position struct {
	Index  int    `json:"i"`
	Byte   int    `json:"b,omitempty"`
	Device int64  `json:"d,omitempty"`
	Backup int64  `json:"a,omitempty"`
	Digest string `json:"h,omitempty"`
}

func (c call) encode(p position) string {
	raw, _ := json.Marshal(p)
	h := hmac.New(sha256.New, c.cursorKey)
	h.Write(raw)
	return base64.RawURLEncoding.EncodeToString(h.Sum(raw))
}
func (c call) decode(cursor string) (position, error) {
	var p position
	if cursor == "" {
		return p, nil
	}
	if len(cursor) > 512 {
		return p, invalidCursor
	}
	data, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil || len(data) <= sha256.Size {
		return p, invalidCursor
	}
	raw := data[:len(data)-sha256.Size]
	h := hmac.New(sha256.New, c.cursorKey)
	h.Write(raw)
	if !hmac.Equal(h.Sum(nil), data[len(raw):]) || json.Unmarshal(raw, &p) != nil {
		return p, invalidCursor
	}
	return p, nil
}

type page struct {
	Cursor string `json:"cursor,omitempty" jsonschema:"Para continuar repita os mesmos parâmetros com o cursor recebido"`
}

func (c call) list(cursor string, load func(int32) ([]json.RawMessage, error)) (object, error) {
	pos, err := c.decode(cursor)
	if err != nil {
		return nil, err
	}
	items, err := load(int32(pos.Index))
	if err != nil {
		return nil, err
	}
	result := object{}
	size := 0
	for i, item := range items {
		encoded, err := json.Marshal(item)
		if err != nil {
			return nil, err
		}
		size += len(encoded) + 1
		if i == 50 || size > maxReply-1000 {
			if i == 0 {
				return nil, advice("Registro muito grande. Consulte o detalhe na interface.")
			}
			result["cursor"] = c.encode(position{Index: pos.Index + i})
			items = items[:i]
			break
		}
	}
	result["itens"] = items
	return result, nil
}
