package handlers

import (
	"fmt"
	"log"
	"mimic/internal/models"
	"mimic/pkg/crypto"
	"net/mail"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/session"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type SetupHandler struct {
	DB    *gorm.DB
	Store *session.Store
}

type SetupReadiness struct {
	DatabaseOK   bool
	SchemaOK     bool
	EncryptionOK bool
	Ready        bool
	DatabaseName string
	Error        string
}

func (h *SetupHandler) readiness() SetupReadiness {
	status := SetupReadiness{}
	sqlDB, err := h.DB.DB()
	if err != nil || sqlDB.Ping() != nil {
		status.Error = "O Mimic não alcançou o PostgreSQL. Confira DATABASE_URL e reinicie o serviço."
		return status
	}
	status.DatabaseOK = true

	if err := h.DB.Raw("SELECT current_database()").Scan(&status.DatabaseName).Error; err != nil {
		status.DatabaseName = "PostgreSQL"
	}
	coreTables := []any{&models.User{}, &models.Node{}, &models.NodeBackup{}, &models.SftpSettings{}}
	status.SchemaOK = true
	for _, model := range coreTables {
		if !h.DB.Migrator().HasTable(model) {
			status.SchemaOK = false
			break
		}
	}
	if !status.SchemaOK {
		status.Error = "Faltam tabelas no banco. Veja os registros da migração e reinicie o Mimic."
		return status
	}

	if err := crypto.ValidateSecretKey(); err != nil {
		status.Error = "A chave de criptografia falta ou é inválida. Confira SECRET_KEY e reinicie o Mimic."
		return status
	}
	status.EncryptionOK = true
	status.Ready = true
	return status
}

func setupAdminView(username, email, errMsg string) fiber.Map {
	return fiber.Map{
		"Title": "Criar administrador", "Step": 2,
		"UsernameValue": username, "EmailValue": email, "Error": errMsg,
	}
}

// bcrypt refuses anything longer. Accented letters take two bytes.
const (
	maxPasswordBytes = 72
	passwordTooLong  = "A senha pode ter até 72 caracteres. Letras com acento contam como dois."
)

func validateInitialAdmin(username, email, password, confirm string) string {
	if username == "" || password == "" || confirm == "" {
		return "Informe o usuário, a senha e a repetição da senha."
	}
	if len(username) < 3 || len(username) > 64 {
		return "O usuário precisa ter de 3 a 64 caracteres."
	}
	if strings.ContainsAny(username, " \t\r\n") {
		return "O usuário não pode ter espaços."
	}
	if email != "" {
		address, err := mail.ParseAddress(email)
		if err != nil || !strings.EqualFold(address.Address, email) {
			return "Informe um e-mail válido."
		}
	}
	if len(password) < 8 {
		return "A senha precisa ter pelo menos 8 caracteres."
	}
	if len(password) > maxPasswordBytes {
		return passwordTooLong
	}
	if password != confirm {
		return "As senhas são diferentes."
	}
	return ""
}

func (h *SetupHandler) GetDatabaseSetup(c *fiber.Ctx) error {
	hasUsers, err := h.hasUsers()
	if err != nil {
		return c.Status(fiber.StatusServiceUnavailable).Render("setup_database", fiber.Map{
			"Title": "Configuração inicial", "Step": 1, "Status": SetupReadiness{Error: "Não foi possível verificar a instalação."},
		})
	}
	if hasUsers {
		return c.Redirect("/login")
	}
	status := h.readiness()
	return c.Render("setup_database", fiber.Map{
		"Title": "Configuração inicial", "Step": 1, "Status": status,
	})
}

func (h *SetupHandler) PostDatabaseSetup(c *fiber.Ctx) error {
	hasUsers, err := h.hasUsers()
	if err != nil {
		return c.Status(fiber.StatusServiceUnavailable).SendString("Não foi possível verificar a instalação")
	}
	if hasUsers {
		return c.Redirect("/login")
	}
	status := h.readiness()
	if !status.Ready {
		return c.Status(fiber.StatusServiceUnavailable).Render("setup_database", fiber.Map{
			"Title": "Configuração inicial", "Step": 1, "Status": status,
		})
	}
	return c.Redirect("/setup/superuser")
}

func (h *SetupHandler) GetCreateSuperuser(c *fiber.Ctx) error {
	hasUsers, err := h.hasUsers()
	if err != nil {
		return c.Status(fiber.StatusServiceUnavailable).SendString("Não foi possível verificar a instalação")
	}
	if hasUsers {
		return c.Redirect("/login")
	}
	if status := h.readiness(); !status.Ready {
		return c.Redirect("/setup")
	}
	return c.Render("setup_superuser", setupAdminView("", "", ""))
}

func (h *SetupHandler) PostCreateSuperuser(c *fiber.Ctx) error {
	userMutationMu.Lock()
	defer userMutationMu.Unlock()
	hasUsers, err := h.hasUsers()
	if err != nil {
		return c.Status(fiber.StatusServiceUnavailable).Render("setup_superuser", setupAdminView("", "", "Não foi possível verificar a instalação."))
	}
	if hasUsers {
		return c.Redirect("/login")
	}

	username := strings.TrimSpace(c.FormValue("username"))
	email := strings.TrimSpace(c.FormValue("email"))
	password := c.FormValue("password")
	confirm := c.FormValue("confirm_password")

	if validationError := validateInitialAdmin(username, email, password, confirm); validationError != "" {
		return c.Status(fiber.StatusBadRequest).Render("setup_superuser", setupAdminView(username, email, validationError))
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).Render("setup_superuser", setupAdminView(username, email, "Não foi possível proteger a senha."))
	}
	user := models.User{
		Username: username,
		Email:    email,
		Password: string(hash),
		Role:     "Administrator",
	}

	if err := h.DB.Create(&user).Error; err != nil {
		log.Printf("[Setup] Failed to create initial administrator: %v", err)
		return c.Status(fiber.StatusInternalServerError).Render("setup_superuser", setupAdminView(username, email, "Não foi possível criar o administrador."))
	}
	writeAuditLog(h.DB, c, "success", "user", "Primeiro administrador criado", "username="+user.Username)

	if h.Store == nil {
		return c.Redirect("/login")
	}
	sess, err := h.Store.Get(c)
	if err != nil || sess.Regenerate() != nil {
		return c.Redirect("/login")
	}
	sess.Set("user_id", user.ID)
	sess.Set("session_version", user.SessionVersion)
	sess.Set("username", user.Username)
	sess.Set("role", user.Role)
	if err := sess.Save(); err != nil {
		log.Printf("[Setup] Administrator created but session could not be saved: %v", err)
		return c.Redirect("/login")
	}
	return c.Redirect("/")
}

func (h *SetupHandler) hasUsers() (bool, error) {
	if !h.DB.Migrator().HasTable(&models.User{}) {
		return false, nil
	}
	var count int64
	if err := h.DB.Model(&models.User{}).Count(&count).Error; err != nil {
		log.Printf("[Setup] Failed to count users: %v", err)
		return false, fmt.Errorf("count users: %w", err)
	}
	return count > 0, nil
}
