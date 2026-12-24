// Package audit records who did what. Never put configuration text, tokens or passwords in detail.
package audit

import (
	"context"
	"encoding/json"
	"fmt"

	"mimic/internal/network/store"
)

// Actor is the author of an action: a user or an MCP token.
type Actor struct {
	UserID  int64
	TokenID int64
}

// Log stores one entry. Pass queries bound to the transaction of the action when there is one.
func Log(ctx context.Context, q *store.Queries, a Actor, action, target string, detail map[string]any) error {
	if detail == nil {
		detail = map[string]any{}
	}
	raw, err := json.Marshal(detail)
	if err != nil {
		return fmt.Errorf("encode audit detail: %w", err)
	}
	p := store.InsertAuditParams{Action: action, Target: target, Detail: raw}
	if a.UserID != 0 {
		p.UserID = &a.UserID
	}
	if a.TokenID != 0 {
		p.TokenID = &a.TokenID
	}
	if err := q.InsertAudit(ctx, p); err != nil {
		return fmt.Errorf("insert audit: %w", err)
	}
	return nil
}
