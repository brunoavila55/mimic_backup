package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"mimic/internal/access"
	"mimic/internal/handlers"
	"mimic/internal/middleware"
	"mimic/internal/models"
	"mimic/internal/network"
	"mimic/internal/network/diagnostics"
	"mimic/internal/network/monitor"
	"mimic/internal/notify"
	"mimic/internal/services/alert"
	"mimic/internal/services/ftp"
	"mimic/internal/services/ping"
	"mimic/internal/services/scheduler"
	"mimic/internal/services/sftp"
	"mimic/internal/services/snmp"
	"mimic/internal/services/ssh"
	"mimic/internal/services/zabbix"
	appcrypto "mimic/pkg/crypto"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/limiter"
	"github.com/gofiber/fiber/v2/middleware/session"
	"github.com/gofiber/template/html/v2"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

var AppVersion string

func assetFingerprint(path string) string {
	contents, err := os.ReadFile(path)
	if err != nil {
		return "unavailable"
	}

	sum := sha256.Sum256(contents)
	return fmt.Sprintf("%x", sum[:8])
}

func main() {

	fmt.Println(`    __  ____           _       `)
	fmt.Println(`   /  |/  (_)___ ___  (_)____  `)
	fmt.Println(`  / /|_/ / / __ ` + "`" + `__ \/ / ___/  `)
	fmt.Println(` / /  / / / / / / / / / /__    `)
	fmt.Println(`/_/  /_/_/_/ /_/ /_/_/\___/  Backup Systems v0.10.0`)
	fmt.Println("===================================================")

	// Database connection
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL is required")
	}
	if err := appcrypto.ValidateSecretKey(); err != nil {
		log.Fatalf("invalid encryption key configuration: %v", err)
	}

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: models.NewLogger(log.Default())})
	if err != nil {
		log.Fatalf("failed to connect database: %v", err)
	}

	// Auto Migrate - ensures schema is always current
	if err := db.AutoMigrate(
		&models.User{},
		&models.Node{},
		&models.BackupRoutine{},
		&models.NodeBackup{},
		&models.AccessAgent{},
		&models.Credential{},
		&models.SftpSettings{},
		&models.SystemLog{},
		&models.AlertRule{},
	); err != nil {
		log.Fatalf("failed to migrate database schema: %v", err)
	}
	for _, statement := range []string{
		// It also counted deleted users, so their names could not be used again.
		"DROP INDEX IF EXISTS idx_users_username",
		"CREATE UNIQUE INDEX IF NOT EXISTS idx_users_username_lower ON users (LOWER(username)) WHERE deleted_at IS NULL",
		"CREATE UNIQUE INDEX IF NOT EXISTS idx_node_backups_success_version ON node_backups (node_id, version) WHERE deleted_at IS NULL AND status = 'success'",
		"CREATE INDEX IF NOT EXISTS idx_node_backups_lookup ON node_backups (node_id, status, created_at DESC)",
		"CREATE INDEX IF NOT EXISTS idx_system_logs_created_at ON system_logs (created_at DESC)",
		// Until 0.10 a failed attempt also moved last_backup_at. Put it back to the last version kept.
		`UPDATE nodes n SET last_backup_at = (SELECT max(s.created_at) FROM node_backups s WHERE s.node_id = n.id AND s.status = 'success' AND s.deleted_at IS NULL)
		 WHERE n.last_status = 'error' AND EXISTS (SELECT 1 FROM node_backups f WHERE f.node_id = n.id AND f.status = 'error'
		   AND f.created_at BETWEEN n.last_backup_at - interval '5 seconds' AND n.last_backup_at)`,
	} {
		if err := db.Exec(statement).Error; err != nil {
			log.Fatalf("failed to install database integrity constraint: %v", err)
		}
	}

	if n, err := models.SealStoredConfigs(db); err != nil {
		log.Printf("[Backup] Stored configurations were not all encrypted: %v", err)
	} else if n > 0 {
		log.Printf("[Backup] %d stored configurations are now encrypted. Keep SECRET_KEY safe: without it they cannot be read.", n)
	}

	sqlDB, err := db.DB()
	if err != nil {
		log.Fatalf("failed to initialize database pool: %v", err)
	}
	sqlDB.SetMaxOpenConns(30)
	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetConnMaxLifetime(time.Hour)

	// Ensure at least one SFTP settings record exists
	var sftpCount int64
	if err := db.Model(&models.SftpSettings{}).Count(&sftpCount).Error; err != nil {
		log.Fatalf("failed to inspect SFTP settings: %v", err)
	}
	if sftpCount == 0 {
		if err := db.Create(&models.SftpSettings{Port: 22}).Error; err != nil {
			log.Fatalf("failed to initialize SFTP settings: %v", err)
		}
	}

	// Network map, configuration analysis and AI connections
	networkCtx, stopNetwork := context.WithCancel(context.Background())
	defer stopNetwork()
	networkModule, err := network.New(networkCtx, dsn, deviceReader(&ssh.SSHService{DB: db}), monitor.Host{Ping: ping.Sweep, Alert: outageAlert(db)}, snmp.Reader{}, zabbix.New(), ftp.Server{Addr: os.Getenv("FTP_ADDR")})
	if err != nil {
		log.Fatalf("failed to start the network module: %v", err)
	}

	// Session Store
	store := session.New(session.Config{
		Expiration:     24 * time.Hour,
		CookieHTTPOnly: true,
		CookieSameSite: "Strict",
		CookieSecure:   strings.EqualFold(os.Getenv("COOKIE_SECURE"), "true"),
	})

	// Scheduler
	sch := scheduler.NewScheduler(db)
	sch.Start()

	// Get Version from Git or Build Flags
	appVersion := AppVersion
	if appVersion == "" {
		appVersion = "0.10.0"
	}

	// Template Engine
	engine := html.New("./templates", ".html")
	engine.Reload(strings.EqualFold(os.Getenv("TEMPLATE_RELOAD"), "true")) // only while editing the templates
	engine.AddFunc("AppVersion", func() string {
		return appVersion
	})
	assetVersions := map[string]string{
		"/static/css/style.css":     assetFingerprint("./static/css/style.css"),
		"/static/css/login.css":     assetFingerprint("./static/css/login.css"),
		"/static/css/workspace.css": assetFingerprint("./static/css/workspace.css"),
	}
	engine.AddFunc("label", handlers.Label)
	engine.AddFunc("AssetVersion", func(path string) string {
		if version, ok := assetVersions[path]; ok {
			return version
		}
		return appVersion
	})
	engine.AddFunc("seq", func(start, end int) []int {
		s := make([]int, end-start+1)
		for i := range s {
			s[i] = start + i
		}
		return s
	})
	engine.AddFunc("deref", func(p *uint) uint {
		if p == nil {
			return 0
		}
		return *p
	})
	engine.AddFunc("split", strings.Split)
	engine.AddFunc("trimSpace", strings.TrimSpace)

	app := fiber.New(fiber.Config{
		Views:     engine,
		AppName:   "Mimic Backup Systems v0.10.0",
		BodyLimit: 8 * 1024 * 1024,
	})
	// AI apps call these from their own servers, without cookies or Origin, so they come before
	// the browser protections. Each one checks its own credentials.
	networkHandler := &handlers.NetworkHandler{Module: networkModule}
	networkHandler.RegisterPublic(app)
	app.Use(middleware.SecurityHeadersAndOrigin())
	app.Get("/health", func(c *fiber.Ctx) error {
		if err := sqlDB.Ping(); err != nil {
			return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"status": "unhealthy"})
		}
		return c.JSON(fiber.Map{"status": "ok"})
	})

	// Static Files
	app.Static("/static", "./static")
	app.Static("/assets", "./frontend/dist/assets")

	// Handlers
	loginGuard, err := handlers.NewLoginGuard(os.Getenv("TRUSTED_PROXIES"))
	if err != nil {
		log.Fatalf("invalid TRUSTED_PROXIES, use networks such as 172.18.0.0/16: %v", err)
	}
	sftpService := &sftp.SftpService{DB: db}
	setupHandler := &handlers.SetupHandler{DB: db, Store: store}
	authHandler := &handlers.AuthHandler{DB: db, Store: store, Guard: loginGuard}
	dashboardHandler := &handlers.DashboardHandler{DB: db}
	nodeHandler := &handlers.NodeHandler{DB: db, HideSecrets: networkModule.HideSecrets}
	settingsHandler := &handlers.SettingsHandler{DB: db, Store: store, Sftp: sftpService}
	formHandler := &handlers.FormHandler{DB: db, Store: store, Sftp: sftpService, NodesChanged: networkModule.NodesChanged}
	apiHandler := &handlers.APIHandler{DB: db, Store: store, Guard: loginGuard, HideSecrets: networkModule.HideSecrets}

	// ── Setup Middleware ───────────────────────────────
	app.Use(middleware.RequireSetup(db))

	// ── JSON API (public foundation) ──────────────────────────
	api := app.Group("/api/v1")
	api.Get("/health", func(c *fiber.Ctx) error {
		if err := sqlDB.Ping(); err != nil {
			return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
				"error": fiber.Map{"code": "database_unavailable", "message": "Banco de dados indisponível."},
			})
		}
		return c.JSON(fiber.Map{"data": fiber.Map{"status": "ok"}})
	})
	api.Post("/auth/login", apiHandler.Login)

	// API authentication is registered before the legacy redirecting middleware
	// so every /api/v1 failure remains JSON.
	protectedAPI := api.Group("", middleware.RequireAPIAuth(store, db))
	protectedAPI.All("/network/*", networkHandler.API)
	protectedAPI.Get("/auth/me", apiHandler.Me)
	protectedAPI.Post("/auth/logout", apiHandler.Logout)
	protectedAPI.Post("/auth/2fa/setup", apiHandler.SetupTwoFactor)
	protectedAPI.Post("/auth/2fa/enable", apiHandler.EnableTwoFactor)
	protectedAPI.Post("/auth/2fa/disable", apiHandler.DisableTwoFactor)
	protectedAPI.Post("/users/:id/2fa/reset", middleware.RequireAPIPermission(access.ManageUsers), apiHandler.ResetUserTwoFactor)
	protectedAPI.Get("/dashboard", apiHandler.Dashboard)
	protectedAPI.Get("/nodes", apiHandler.ListNodes)
	protectedAPI.Get("/nodes/options", middleware.RequireAPIPermission(access.ManageNodes), formHandler.NodeOptions)
	protectedAPI.Post("/nodes", middleware.RequireAPIPermission(access.ManageNodes), formHandler.SaveNode)
	protectedAPI.Post("/nodes/import", middleware.RequireAPIPermission(access.ManageNodes), formHandler.ImportNodesCSV)
	protectedAPI.Post("/nodes/:id", middleware.RequireAPIPermission(access.ManageNodes), formHandler.SaveNode)
	protectedAPI.Get("/nodes/:id", apiHandler.Node)
	protectedAPI.Post("/nodes/:id/reset-host-key", middleware.RequireAPIPermission(access.ManageNodes), apiHandler.ResetNodeHostKey)
	protectedAPI.Get("/backups/diff/compare", apiHandler.CompareBackups)
	protectedAPI.Get("/backups/:id/diff", apiHandler.BackupDiff)
	protectedAPI.Get("/backups/:id", apiHandler.Backup)
	protectedAPI.Get("/profile", apiHandler.Profile)
	protectedAPI.Get("/credentials", middleware.RequireAPIPermission(access.ManageOperations), apiHandler.Credentials)
	protectedAPI.Get("/routines", middleware.RequireAPIPermission(access.ManageOperations), apiHandler.Routines)
	protectedAPI.Get("/users", middleware.RequireAPIPermission(access.ManageUsers), apiHandler.Users)
	protectedAPI.Get("/logs", middleware.RequireAPIPermission(access.ViewAudit), apiHandler.Logs)
	protectedAPI.Get("/alerts", middleware.RequireAPIPermission(access.ManageSystem), apiHandler.Alerts)
	protectedAPI.Get("/sftp", middleware.RequireAPIPermission(access.ManageSystem), apiHandler.SFTPSettings)
	protectedAPI.Get("/export", middleware.RequireAPIPermission(access.ExportBackups), apiHandler.ExportStatus)
	api.All("/*", func(c *fiber.Ctx) error {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": fiber.Map{"code": "not_found", "message": "Endereço da API não encontrado."},
		})
	})

	// ── Setup Routes (public) ─────────────────────────
	app.Get("/setup", setupHandler.GetDatabaseSetup)
	app.Post("/setup", setupHandler.PostDatabaseSetup)
	app.Get("/setup/superuser", setupHandler.GetCreateSuperuser)
	setupLimiter := limiter.New(limiter.Config{Max: 10, Expiration: time.Minute})
	app.Post("/setup/superuser", setupLimiter, setupHandler.PostCreateSuperuser)

	// The network screens. The page itself is public: it asks for the login when needed.
	app.Get("/network", networkHandler.Page)
	app.Get("/network/*", networkHandler.Page)
	app.Get("/tv", networkHandler.Page)

	// ── Auth Routes (public) ──────────────────────────
	// The React screens are the default. Without them compiled, or with SPA_ENABLED=false, the older pages answer.
	_, spaErr := os.Stat("./frontend/dist/index.html")
	spaEnabled := strings.EqualFold(os.Getenv("SPA_ENABLED"), "true") || (os.Getenv("SPA_ENABLED") == "" && spaErr == nil)
	serveSPA := func(c *fiber.Ctx) error {
		if _, err := os.Stat("./frontend/dist/index.html"); err != nil {
			return c.Status(fiber.StatusServiceUnavailable).SendString("A interface não foi compilada")
		}
		return c.SendFile("./frontend/dist/index.html")
	}
	if spaEnabled {
		app.Get("/login", serveSPA)
	} else {
		app.Get("/login", authHandler.GetLogin)
	}
	app.Post("/login", authHandler.PostLogin)
	app.Post("/logout", authHandler.Logout)

	// ── Auth Middleware ───────────────────────────────
	app.Use(middleware.RequireAuth(store, db))

	// ── Dashboard ─────────────────────────────────────
	if spaEnabled {
		app.Get("/", serveSPA)
	} else {
		app.Get("/", dashboardHandler.GetDashboard)
	}

	// ── Nodes ─────────────────────────────────────────
	if spaEnabled {
		app.Get("/nodes", serveSPA)
	} else {
		app.Get("/nodes", nodeHandler.ListNodes)
	}
	if spaEnabled {
		for _, path := range []string{"/nodes/new", "/nodes/import", "/nodes/:id/edit"} {
			app.Get(path, serveSPA)
		}
	} else {
		app.Get("/nodes/new", middleware.RequirePermission(access.ManageNodes), formHandler.NewNode)
		app.Get("/nodes/import", middleware.RequirePermission(access.ManageNodes), formHandler.ImportNodesForm)
		app.Get("/nodes/:id/edit", middleware.RequirePermission(access.ManageNodes), formHandler.EditNode)
	}
	app.Post("/nodes/import", middleware.RequirePermission(access.ManageNodes), formHandler.ImportNodesCSV)
	app.Get("/nodes/export", middleware.RequirePermission(access.ManageNodes), nodeHandler.ExportNodesCSV)
	if spaEnabled {
		app.Get("/nodes/:id", serveSPA)
	} else {
		app.Get("/nodes/:id", nodeHandler.NodeDetails)
	}
	app.Get("/nodes/:id/delete", middleware.RequirePermission(access.ManageNodes), formHandler.DeleteNodeConfirm)
	app.Post("/nodes/save", middleware.RequirePermission(access.ManageNodes), formHandler.SaveNode)
	app.Post("/nodes/save/:id", middleware.RequirePermission(access.ManageNodes), formHandler.SaveNode)
	app.Post("/nodes/:id/snooze", middleware.RequirePermission(access.ManageNodes), formHandler.SnoozeNode)
	app.Post("/nodes/:id/delete", middleware.RequirePermission(access.ManageNodes), formHandler.DeleteNode)
	app.Delete("/nodes/:id", middleware.RequirePermission(access.ManageNodes), formHandler.DeleteNode)
	app.Get("/backups/:id/content", nodeHandler.GetBackupContent)
	app.Get("/backups/:id/diff", nodeHandler.GetBackupDiff)
	app.Get("/backups/diff/compare", middleware.RequireAdmin(), nodeHandler.CompareBackups)

	// ── Settings Hub ──────────────────────────────────
	spaOrLegacy := func(legacy fiber.Handler) fiber.Handler {
		return func(c *fiber.Ctx) error {
			// A partial must never receive the whole React page.
			if spaEnabled && c.Query("legacy") != "1" && c.Get("HX-Request") != "true" {
				return serveSPA(c)
			}
			return legacy(c)
		}
	}
	app.Get("/settings", spaOrLegacy(settingsHandler.GetSettings))
	app.Get("/settings/users", middleware.RequireAdmin(), spaOrLegacy(settingsHandler.GetUsersTab))
	app.Get("/settings/credentials", middleware.RequirePermission(access.ManageOperations), spaOrLegacy(settingsHandler.GetCredentialsTab))
	app.Get("/settings/routines", middleware.RequirePermission(access.ManageOperations), spaOrLegacy(settingsHandler.GetRoutinesTab))
	app.Get("/settings/sftp", middleware.RequirePermission(access.ManageSystem), spaOrLegacy(settingsHandler.GetSFTPTab))
	app.Get("/settings/sftp/explore", middleware.RequirePermission(access.ManageSystem), settingsHandler.GetSFTPExplore)
	app.Get("/settings/export", middleware.RequirePermission(access.ExportBackups), spaOrLegacy(settingsHandler.GetExportTab))
	app.Get("/settings/alerts", middleware.RequirePermission(access.ManageSystem), spaOrLegacy(settingsHandler.GetAlertsTab))
	app.Get("/settings/logs", middleware.RequirePermission(access.ViewAudit), spaOrLegacy(settingsHandler.GetLogsTab))
	app.Get("/settings/profile", spaOrLegacy(settingsHandler.GetProfileTab))
	if spaEnabled {
		// These exist only in React.
		for _, tab := range []string{"ia", "monitoramento", "unm", "mascaras", "locais", "historico"} {
			app.Get("/settings/"+tab, serveSPA)
		}
	}

	// ── Settings Forms ────────────────────────────────
	app.Get("/settings/users/new", middleware.RequireAdmin(), formHandler.NewUser)
	app.Get("/settings/users/:id/edit", middleware.RequireAdmin(), formHandler.EditUser)
	app.Get("/settings/credentials/new", middleware.RequirePermission(access.ManageOperations), formHandler.NewCredential)
	app.Get("/settings/credentials/:id/edit", middleware.RequirePermission(access.ManageOperations), formHandler.EditCredential)
	app.Get("/settings/routines/new", middleware.RequirePermission(access.ManageOperations), formHandler.NewRoutine)
	app.Get("/settings/routines/:id/edit", middleware.RequirePermission(access.ManageOperations), formHandler.EditRoutine)
	app.Get("/settings/alerts/new", middleware.RequirePermission(access.ManageSystem), formHandler.NewAlertRule)
	app.Get("/settings/alerts/:id/edit", middleware.RequirePermission(access.ManageSystem), formHandler.EditAlertRule)

	// ── Settings Actions ──────────────────────────────
	app.Post("/settings/users/save", middleware.RequireAdmin(), formHandler.SaveUser)
	app.Post("/settings/users/save/:id", middleware.RequireAdmin(), formHandler.SaveUser)
	app.Post("/settings/credentials/save", middleware.RequirePermission(access.ManageOperations), formHandler.SaveCredential)
	app.Post("/settings/credentials/save/:id", middleware.RequirePermission(access.ManageOperations), formHandler.SaveCredential)
	app.Post("/settings/routines/save", middleware.RequirePermission(access.ManageOperations), formHandler.SaveRoutine)
	app.Post("/settings/routines/save/:id", middleware.RequirePermission(access.ManageOperations), formHandler.SaveRoutine)
	app.Post("/settings/alerts/save", middleware.RequirePermission(access.ManageSystem), formHandler.SaveAlertRule)
	app.Post("/settings/alerts/save/:id", middleware.RequirePermission(access.ManageSystem), formHandler.SaveAlertRule)
	app.Post("/settings/alerts/test", middleware.RequirePermission(access.ManageSystem), formHandler.TestAlertRule)

	// ── Delete Actions ────────────────────────────────
	app.Delete("/settings/users/:id", middleware.RequireAdmin(), formHandler.DeleteUser)
	app.Delete("/settings/credentials/:id", middleware.RequirePermission(access.ManageOperations), formHandler.DeleteCredential)
	app.Delete("/settings/routines/:id", middleware.RequirePermission(access.ManageOperations), formHandler.DeleteRoutine)
	app.Delete("/settings/alerts/:id", middleware.RequirePermission(access.ManageSystem), formHandler.DeleteAlertRule)
	app.Post("/settings/sftp/save", middleware.RequirePermission(access.ManageSystem), formHandler.SaveSettings)
	app.Post("/settings/sftp/test", middleware.RequirePermission(access.ManageSystem), formHandler.TestSFTPConnection)
	app.Post("/settings/profile/save", formHandler.SaveProfile)
	app.Post("/settings/export/sync", middleware.RequirePermission(access.ExportBackups), formHandler.PostSync)
	app.Post("/backups/:backup_id/export", middleware.RequirePermission(access.ExportBackups), formHandler.ExportBackup)

	// ── HTMX Actions ──────────────────────────────────
	app.Post("/trigger-backups", middleware.RequirePermission(access.RunBackups), func(c *fiber.Ctx) error {
		if !sch.StartBackupCycle() {
			notify.Set(c, "Já existe uma rodada de backups em andamento.", "warning")
			return c.SendStatus(fiber.StatusConflict)
		}
		return c.SendStatus(fiber.StatusAccepted)
	})

	app.Post("/nodes/:id/trigger", middleware.RequirePermission(access.RunBackups), func(c *fiber.Ctx) error {
		id := c.Params("id")
		var node models.Node
		if err := db.Preload("Credential").Preload("AccessAgent").Where("id = ?", id).First(&node).Error; err != nil {
			notify.Set(c, "Equipamento não encontrado", "error")
			return c.SendStatus(fiber.StatusNotFound)
		}
		if !sch.StartBackup(&node) {
			notify.Set(c, "O backup deste equipamento já está em andamento.", "warning")
			return c.SendStatus(fiber.StatusConflict)
		}
		notify.Set(c, "Backup iniciado. O resultado aparece em instantes.", "success")
		return c.SendStatus(200)
	})

	port := os.Getenv("PORT")
	if port == "" {
		port = "3000"
	}

	log.Printf("[System] Mimic Engine running on port %s", port)
	log.Printf("[Database] Connected to PostgreSQL")
	log.Printf("[Scheduler] Backup engine started (Interval: 1m)")

	serverErr := make(chan error, 1)
	go func() { serverErr <- app.Listen(fmt.Sprintf(":%s", port)) }()

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	select {
	case sig := <-signals:
		log.Printf("[System] Received %s, shutting down", sig)
	case err := <-serverErr:
		if err != nil {
			log.Printf("[System] HTTP server stopped: %v", err)
		}
	}

	if err := app.Shutdown(); err != nil {
		log.Printf("[System] Graceful HTTP shutdown failed: %v", err)
	}
	sch.Stop()
	stopNetwork()
	networkModule.Close()
	if err := sqlDB.Close(); err != nil {
		log.Printf("[Database] Failed to close connection pool: %v", err)
	}
}

// outageAlert tells people about a device that stopped or came back, by the same rules as the backups.
func outageAlert(db *gorm.DB) func(context.Context, *int64, string) error {
	return func(ctx context.Context, nodeID *int64, text string) error {
		group := ""
		if nodeID != nil {
			if err := db.WithContext(ctx).Model(&models.Node{}).Where("id = ?", *nodeID).Pluck("group", &group).Error; err != nil {
				return err
			}
		}
		var rules []models.AlertRule
		if err := db.WithContext(ctx).Where("enabled AND alert_on_down AND (target_group IN ('*', 'Global') OR target_group = ?)", group).Find(&rules).Error; err != nil {
			return err
		}
		for _, rule := range rules {
			alert.Dispatch(db, rule, text)
		}
		return nil
	}
}

// deviceReader lends the SSH access of Mimic to the network module, which has none.
func deviceReader(service *ssh.SSHService) diagnostics.Device {
	translate := func(err error) error {
		var refused ssh.ErrDiagnostics
		if errors.As(err, &refused) {
			return diagnostics.Refusal(refused)
		}
		return err
	}
	return diagnostics.Device{
		Collect: func(ctx context.Context, nodeID int64, kinds []string, address, iface string) ([]diagnostics.Result, error) {
			collected, err := service.Diagnose(ctx, nodeID, kinds, address, iface)
			results := make([]diagnostics.Result, len(collected))
			for i, r := range collected {
				results[i] = diagnostics.Result{Kind: r.Kind, Text: r.Text, Error: r.Error}
			}
			return results, translate(err)
		},
		Check: func(ctx context.Context, nodeID int64, commands []string) ([]string, error) {
			safe, err := service.CheckQueries(ctx, nodeID, commands)
			return safe, translate(err)
		},
		Query: func(ctx context.Context, nodeID int64, commands []string) ([]diagnostics.Result, error) {
			answers, err := service.Query(ctx, nodeID, commands)
			results := make([]diagnostics.Result, len(answers))
			for i, r := range answers {
				results[i] = diagnostics.Result{Kind: r.Command, Text: r.Text, Error: r.Error, Partial: r.Partial}
			}
			return results, translate(err)
		},
	}
}
