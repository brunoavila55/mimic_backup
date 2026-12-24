package handlers

import (
	"mimic/internal/models"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/session"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type AuthHandler struct {
	DB    *gorm.DB
	Store *session.Store
}

// dummyPasswordHash is compared against when a username does not exist, so that
// bcrypt runs on every login attempt regardless of whether the user is real.
// This keeps failed-login response time independent of username existence and
// prevents timing-based username enumeration.
var dummyPasswordHash = func() string {
	hash, err := bcrypt.GenerateFromPassword([]byte("mimic-dummy-password-for-timing-safety"), bcrypt.DefaultCost)
	if err != nil {
		panic("failed to precompute dummy password hash: " + err.Error())
	}
	return string(hash)
}()

func (h *AuthHandler) GetLogin(c *fiber.Ctx) error {
	sess, err := h.Store.Get(c)
	if err == nil && sess.Get("user_id") != nil {
		return c.Redirect("/", 302)
	}
	return c.Render("login", fiber.Map{"Title": "Login"})
}

func (h *AuthHandler) PostLogin(c *fiber.Ctx) error {
	username := c.FormValue("username")
	password := c.FormValue("password")

	var user models.User
	userFound := h.DB.Where("username = ?", username).First(&user).Error == nil

	hash := dummyPasswordHash
	if userFound && user.Password != "" {
		hash = user.Password
	}
	// Always run bcrypt, even for unknown usernames, so response time does not
	// leak whether the username exists.
	passwordMatches := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil

	if !userFound || !passwordMatches {
		writeAuditLog(h.DB, c, "warning", "auth", "Falha de login", "username="+username)
		return c.Render("login", fiber.Map{"Title": "Login", "Error": "Usuário ou senha incorretos", "LoginUsername": username})
	}

	sess, err := h.Store.Get(c)
	if err != nil {
		return c.Render("login", fiber.Map{"Title": "Login", "Error": "Erro na sessão", "LoginUsername": username})
	}
	if err := sess.Regenerate(); err != nil {
		return c.Render("login", fiber.Map{"Title": "Login", "Error": "Erro na sessão", "LoginUsername": username})
	}

	sess.Set("user_id", user.ID)
	sess.Set("session_version", user.SessionVersion)
	sess.Set("username", user.Username)
	sess.Set("role", user.Role)
	sess.Set("avatar", user.Avatar)
	if err := sess.Save(); err != nil {
		return c.Render("login", fiber.Map{"Title": "Login", "Error": "Erro ao salvar a sessão", "LoginUsername": username})
	}
	writeAuditLog(h.DB, c, "success", "auth", "Usuário entrou", "username="+user.Username)

	return c.Redirect("/", 302)
}

func (h *AuthHandler) Logout(c *fiber.Ctx) error {
	writeAuditLog(h.DB, c, "info", "auth", "Usuário saiu", "")
	sess, err := h.Store.Get(c)
	if err == nil {
		if err := sess.Destroy(); err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Não foi possível encerrar a sessão")
		}
	}
	return c.Redirect("/login", 302)
}
