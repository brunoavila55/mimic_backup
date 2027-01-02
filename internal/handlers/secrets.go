package handlers

import (
	"context"
	"fmt"
	"log"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"

	"mimic/internal/access"
	"mimic/internal/models"
)

// HideSecrets returns a configuration without passwords and keys.
type HideSecrets func(ctx context.Context, config string) (string, error)

// protectConfigs hides the passwords of the configurations before they leave the server. Only
// ?original=1 keeps them, for who may see them, and each time is recorded first.
func protectConfigs(c *fiber.Ctx, db *gorm.DB, hide HideSecrets, backups ...*models.NodeBackup) *fiber.Error {
	if c.QueryBool("original") {
		role, _ := c.Locals("role").(string)
		if !access.Allows(role, access.ViewSecrets) {
			return fiber.NewError(fiber.StatusForbidden, "Só administradores podem ver as senhas.")
		}
		for _, b := range backups {
			entry := models.SystemLog{Level: "warning", Category: "backup", Message: "Backup aberto com as senhas",
				Details: fmt.Sprintf("actor=%v backup_id=%d node_id=%d version=%d", c.Locals("username"), b.ID, b.NodeID, b.Version)}
			if err := db.Create(&entry).Error; err != nil {
				log.Printf("[Audit] Failed to record access to secrets: %v", err)
				return fiber.NewError(fiber.StatusInternalServerError, "Não foi possível registrar o acesso, então as senhas não foram mostradas.")
			}
		}
		return nil
	}
	for _, b := range backups {
		if b.Config == "" {
			continue
		}
		if hide == nil {
			return fiber.NewError(fiber.StatusInternalServerError, "Não foi possível ocultar as senhas deste backup.")
		}
		text, err := hide(c.UserContext(), b.Config)
		if err != nil {
			log.Printf("[Backup] Failed to hide the secrets of backup %d: %v", b.ID, err)
			return fiber.NewError(fiber.StatusUnprocessableEntity, "Não foi possível ocultar as senhas deste backup, então ele não pode ser mostrado.")
		}
		b.Config = text
	}
	return nil
}

func secretsError(c *fiber.Ctx, err *fiber.Error) error {
	code := "secrets_hidden"
	if err.Code == fiber.StatusForbidden {
		code = "forbidden"
	}
	return writeAPIError(c, err.Code, code, err.Message, nil)
}
