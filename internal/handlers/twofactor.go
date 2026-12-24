package handlers

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"

	"mimic/internal/models"
	"mimic/pkg/crypto"
	"mimic/pkg/totp"

	"github.com/gofiber/fiber/v2"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"rsc.io/qr"
)

const recoveryCodeCount = 8

// cleanCode accepts codes typed with spaces or hyphens.
func cleanCode(s string) string {
	return strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(s))
}

func hashCode(code string) string {
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}

func newRecoveryCodes() (codes []string, stored string) {
	hashes := make([]string, recoveryCodeCount)
	for i := range hashes {
		code := rand.Text()[:16] // 80 random bits, so a plain hash is enough
		codes = append(codes, strings.Join([]string{code[:4], code[4:8], code[8:12], code[12:]}, "-"))
		hashes[i] = hashCode(code)
	}
	return codes, strings.Join(hashes, ",")
}

// checkCode accepts a code of the app or a recovery code. Each one works once, also when two
// requests arrive together: the update only matches while the code is unused.
func checkCode(db *gorm.DB, g *LoginGuard, user *models.User, input string) *loginError {
	key := fmt.Sprintf("code:%d", user.ID)
	if !g.take(key, wrongCodes, loginBlock) {
		return errTooMany
	}
	input = cleanCode(input)
	secret, err := crypto.Decrypt(user.TOTPSecret)
	if err != nil {
		return errCode
	}
	used := db.Model(&models.User{}).Where("id = ?", user.ID)
	if step, ok := totp.Verify(secret, input, time.Now()); ok {
		used = used.Where("totp_last_step < ?", step).Update("totp_last_step", step)
	} else {
		hashes := strings.Split(user.RecoveryCodes, ",")
		i := slices.Index(hashes, hashCode(input))
		if i < 0 {
			return errCode
		}
		used = used.Where("recovery_codes = ?", user.RecoveryCodes).Update("recovery_codes", strings.Join(slices.Delete(hashes, i, i+1), ","))
	}
	if used.Error != nil || used.RowsAffected != 1 {
		return errCode
	}
	g.reset(key)
	return nil
}

// currentUser loads the signed-in person and confirms their password, so an unlocked computer is
// not enough to change the verification. Errors are 422: a 401 would end the session.
func (h *APIHandler) currentUser(c *fiber.Ctx, password string) (*models.User, *loginError) {
	var user models.User
	if err := h.DB.First(&user, c.Locals("user_id")).Error; err != nil {
		return nil, &loginError{fiber.StatusNotFound, "not_found", "Perfil não encontrado."}
	}
	key := fmt.Sprintf("confirm:%d", user.ID)
	if !h.Guard.take(key, wrongPasswords, loginBlock) {
		return nil, errTooMany
	}
	if bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(password)) != nil {
		return nil, &loginError{fiber.StatusUnprocessableEntity, "invalid_password", "Senha incorreta."}
	}
	h.Guard.reset(key)
	return &user, nil
}

func refuse(c *fiber.Ctx, e *loginError) error {
	return writeAPIError(c, e.status, e.code, e.message, nil)
}

var errUnavailable = &loginError{fiber.StatusInternalServerError, "two_factor_unavailable", "Não foi possível salvar a verificação em duas etapas."}

type twoFactorInput struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

// SetupTwoFactor creates the secret. It only counts after EnableTwoFactor proves the app has it.
func (h *APIHandler) SetupTwoFactor(c *fiber.Ctx) error {
	var input twoFactorInput
	if err := c.BodyParser(&input); err != nil {
		return writeAPIError(c, fiber.StatusBadRequest, "invalid_request", "O pedido é inválido.", nil)
	}
	user, failure := h.currentUser(c, input.Password)
	if failure != nil {
		return refuse(c, failure)
	}
	secret := totp.NewSecret()
	encrypted, err := crypto.Encrypt(secret)
	if err != nil {
		return refuse(c, errUnavailable)
	}
	uri := totp.URI("Mimic", user.Username, secret)
	image, err := qr.Encode(uri, qr.M)
	if err != nil {
		return refuse(c, errUnavailable)
	}
	result := h.DB.Model(&models.User{}).Where("id = ? AND NOT totp_enabled", user.ID).
		Updates(map[string]any{"totp_secret": encrypted, "totp_last_step": 0})
	if result.Error != nil {
		return refuse(c, errUnavailable)
	}
	if result.RowsAffected != 1 {
		return writeAPIError(c, fiber.StatusConflict, "already_enabled", "A verificação em duas etapas já está ligada.", nil)
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(fiber.Map{"data": fiber.Map{
		"secret": secret, "uri": uri, "qr": "data:image/png;base64," + base64.StdEncoding.EncodeToString(image.PNG()),
	}})
}

// EnableTwoFactor turns the verification on and ends the other sessions of the person.
func (h *APIHandler) EnableTwoFactor(c *fiber.Ctx) error {
	var input twoFactorInput
	if err := c.BodyParser(&input); err != nil {
		return writeAPIError(c, fiber.StatusBadRequest, "invalid_request", "O pedido é inválido.", nil)
	}
	var user models.User
	if err := h.DB.First(&user, c.Locals("user_id")).Error; err != nil || user.TOTPEnabled || user.TOTPSecret == "" {
		return writeAPIError(c, fiber.StatusConflict, "not_started", "Comece de novo pela leitura do QR code.", nil)
	}
	user.RecoveryCodes = "" // only the app proves the app
	if failure := checkCode(h.DB, h.Guard, &user, input.Code); failure != nil {
		if failure == errCode {
			failure = &loginError{fiber.StatusUnprocessableEntity, errCode.code, "Código incorreto. Confira se a hora do celular está automática."}
		}
		return refuse(c, failure)
	}
	codes, stored := newRecoveryCodes()
	if failure := h.saveTwoFactor(c, &user, map[string]any{"totp_enabled": true, "recovery_codes": stored}); failure != nil {
		return refuse(c, failure)
	}
	writeAuditLog(h.DB, c, "success", "auth", "Verificação em duas etapas ligada", "username="+user.Username)
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(fiber.Map{"data": fiber.Map{"recovery_codes": codes}})
}

func (h *APIHandler) DisableTwoFactor(c *fiber.Ctx) error {
	var input twoFactorInput
	if err := c.BodyParser(&input); err != nil {
		return writeAPIError(c, fiber.StatusBadRequest, "invalid_request", "O pedido é inválido.", nil)
	}
	user, failure := h.currentUser(c, input.Password)
	if failure != nil {
		return refuse(c, failure)
	}
	if user.TOTPEnabled {
		if failure := checkCode(h.DB, h.Guard, user, input.Code); failure != nil {
			return refuse(c, &loginError{max(failure.status, fiber.StatusUnprocessableEntity), failure.code, failure.message})
		}
	}
	if failure := h.saveTwoFactor(c, user, twoFactorOff()); failure != nil {
		return refuse(c, failure)
	}
	writeAuditLog(h.DB, c, "warning", "auth", "Verificação em duas etapas desligada", "username="+user.Username)
	return c.JSON(fiber.Map{"data": fiber.Map{"two_factor": false}})
}

// ResetUserTwoFactor is for who lost the phone and the recovery codes. The person signs in again
// with the password only.
func (h *APIHandler) ResetUserTwoFactor(c *fiber.Ctx) error {
	id, err := c.ParamsInt("id")
	if err != nil || id < 1 {
		return writeAPIError(c, fiber.StatusBadRequest, "invalid_id", "Usuário inválido.", nil)
	}
	if fmt.Sprint(id) == fmt.Sprint(c.Locals("user_id")) {
		return writeAPIError(c, fiber.StatusConflict, "own_account", "Desligue a sua verificação em Meu perfil.", nil)
	}
	var user models.User
	if err := h.DB.First(&user, id).Error; err != nil {
		return writeAPIError(c, fiber.StatusNotFound, "not_found", "Usuário não encontrado.", nil)
	}
	updates := twoFactorOff()
	updates["session_version"] = gorm.Expr("session_version + 1")
	if err := h.DB.Model(&models.User{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		return refuse(c, errUnavailable)
	}
	writeAuditLog(h.DB, c, "warning", "auth", "Verificação em duas etapas desligada por um administrador", "username="+user.Username)
	return c.JSON(fiber.Map{"data": fiber.Map{"two_factor": false}})
}

func twoFactorOff() map[string]any {
	return map[string]any{"totp_enabled": false, "totp_secret": "", "totp_last_step": 0, "recovery_codes": ""}
}

// saveTwoFactor applies the change, ends every session of the person and keeps this one.
func (h *APIHandler) saveTwoFactor(c *fiber.Ctx, user *models.User, updates map[string]any) *loginError {
	updates["session_version"] = user.SessionVersion + 1
	result := h.DB.Model(&models.User{}).Where("id = ? AND session_version = ?", user.ID, user.SessionVersion).Updates(updates)
	if result.Error != nil || result.RowsAffected != 1 {
		return errUnavailable
	}
	user.SessionVersion++
	// The change is saved. If the session is not, the person only has to sign in again.
	if sess, err := h.Store.Get(c); err == nil {
		sess.Set("session_version", user.SessionVersion)
		_ = sess.Save()
	}
	return nil
}
