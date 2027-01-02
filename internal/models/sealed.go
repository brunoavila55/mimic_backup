package models

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"gorm.io/gorm"
	"gorm.io/gorm/schema"

	"mimic/pkg/crypto"
)

func init() { schema.RegisterSerializer("sealed", sealed{}) }

// sealed keeps a column encrypted in the database and readable in the struct.
type sealed struct{}

func (sealed) Scan(ctx context.Context, field *schema.Field, dst reflect.Value, value any) error {
	var stored string
	switch v := value.(type) {
	case nil:
	case string:
		stored = v
	case []byte:
		stored = string(v)
	default:
		return fmt.Errorf("sealed column %s: unexpected %T", field.DBName, value)
	}
	text, err := crypto.OpenText(stored)
	if err != nil {
		return err
	}
	field.ReflectValueOf(ctx, dst).SetString(text)
	return nil
}

func (sealed) Value(_ context.Context, field *schema.Field, _ reflect.Value, value any) (any, error) {
	text, ok := value.(string)
	if !ok {
		return nil, fmt.Errorf("sealed column %s: unexpected %T", field.DBName, value)
	}
	return crypto.SealText(text)
}

// SealStoredConfigs encrypts the configurations that an older Mimic stored as plain text.
// It can stop at any point: what is left is sealed on the next start and stays readable until then.
func SealStoredConfigs(db *gorm.DB) (int, error) {
	type row struct {
		ID     uint
		Config string
	}
	var newest []row
	if err := db.Raw("SELECT id, config FROM node_backups WHERE config LIKE ? ORDER BY id DESC LIMIT 1", crypto.SealedPrefix+"%").Scan(&newest).Error; err != nil {
		return 0, err
	}
	for _, r := range newest {
		// With another key, sealing more would only mix two keys in the same table.
		if _, err := crypto.OpenText(r.Config); err != nil {
			return 0, fmt.Errorf("backup %d: %w", r.ID, err)
		}
	}
	total := 0
	for {
		var rows []row
		if err := db.Raw("SELECT id, config FROM node_backups WHERE config <> '' AND config NOT LIKE ? ORDER BY id LIMIT 50", crypto.SealedPrefix+"%").Scan(&rows).Error; err != nil {
			return total, err
		}
		if len(rows) == 0 {
			return total, nil
		}
		for _, r := range rows {
			text, err := crypto.SealText(r.Config)
			if err != nil {
				return total, err
			}
			// The only copy is about to be replaced, so prove that it can be read back.
			if back, err := crypto.OpenText(text); err != nil || back != r.Config {
				return total, errors.Join(fmt.Errorf("backup %d: sealed text does not match", r.ID), err)
			}
			if err := db.Exec("UPDATE node_backups SET config = ? WHERE id = ?", text, r.ID).Error; err != nil {
				return total, err
			}
			total++
		}
	}
}
