package handlers

import (
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log"
	"mimic/internal/access"
	"mimic/internal/models"
	"mimic/internal/notify"
	"mimic/internal/services/alert"
	"mimic/internal/services/scheduler"
	"mimic/internal/services/sftp"
	"mimic/pkg/crypto"
	"net/http"
	"net/mail"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/session"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type FormHandler struct {
	DB    *gorm.DB
	Store *session.Store
	Sftp  *sftp.SftpService
	Now   func() time.Time
	// NodesChanged brings a change in the nodes to the network map right away. Optional.
	NodesChanged func(context.Context)
}

func (h *FormHandler) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

func (h *FormHandler) nodesChanged() {
	if h.NodesChanged == nil {
		return
	}
	// Fiber reuses its request context after the answer, so it must not reach the database driver.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	h.NodesChanged(ctx)
}

func cloneUintPtr(p *uint) *uint {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func sameUintPtr(a, b *uint) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func nextRunForNodeSchedule(tx *gorm.DB, after time.Time, node models.Node) time.Time {
	frequency := node.Frequency
	backupHour := node.BackupHour
	backupDay := node.BackupDay
	if node.ScheduleType == "routine" && node.RoutineID != nil {
		var routine models.BackupRoutine
		if err := tx.First(&routine, *node.RoutineID).Error; err == nil {
			frequency = routine.Frequency
			backupHour = routine.BackupHour
			backupDay = routine.BackupDay
		}
	}
	return scheduler.NextRunForSchedule(after, frequency, backupHour, backupDay)
}

var userMutationMu sync.Mutex

func setNotification(c *fiber.Ctx, message, kind string) {
	setNotificationWithEvents(c, message, kind)
}

func setNotificationWithEvents(c *fiber.Ctx, message, kind string, events ...string) {
	notify.Set(c, message, kind, events...)
}

// ── Node Forms ─────────────────────────────────────────

var supportedNodeVendors = map[string]bool{
	"cisco":     true,
	"mikrotik":  true,
	"huawei":    true,
	"juniper":   true,
	"hillstone": true,
}

var supportedNodeFrequencies = map[string]bool{
	"1":   true,
	"6":   true,
	"12":  true,
	"24":  true,
	"168": true,
}

func normalizeCSVHeader(col string) string {
	col = strings.TrimSpace(col)
	col = strings.TrimPrefix(col, "\ufeff")
	return strings.ToLower(strings.TrimSpace(col))
}

func parseCSVBool(value string, fallback bool) (bool, bool) {
	if strings.TrimSpace(value) == "" {
		return fallback, true
	}

	switch strings.ToLower(strings.TrimSpace(value)) {
	case "true", "1", "yes", "y", "on", "sim":
		return true, true
	case "false", "0", "no", "n", "off", "nao":
		return false, true
	default:
		return fallback, false
	}
}

func normalizeNodeVendor(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

func normalizeNodeGroup(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "General"
	}

	parts := strings.Fields(value)
	for i, part := range parts {
		lower := strings.ToLower(part)
		if r, size := utf8.DecodeRuneInString(lower); size > 0 {
			parts[i] = strings.ToUpper(string(r)) + lower[size:]
		}
	}
	return strings.Join(parts, " ")
}

func normalizeNodeTags(value string) string {
	fields := strings.FieldsFunc(value, func(r rune) bool {
		return r == ',' || r == ';' || r == '|'
	})

	seen := make(map[string]bool)
	tags := make([]string, 0, len(fields))
	for _, field := range fields {
		tag := strings.ToLower(strings.TrimSpace(field))
		tag = strings.Join(strings.Fields(tag), "-")
		if tag == "" || seen[tag] {
			continue
		}
		seen[tag] = true
		tags = append(tags, tag)
	}

	return strings.Join(tags, ", ")
}

func validateNodeSchedule(scheduleType, frequency, backupHour, backupDay string) error {
	if scheduleType != "individual" && scheduleType != "routine" {
		return fmt.Errorf("tipo de agendamento inválido")
	}
	if frequency != "" && !supportedNodeFrequencies[frequency] {
		return fmt.Errorf("frequência inválida")
	}
	if backupHour != "" {
		if _, err := time.Parse("15:04", backupHour); err != nil {
			return fmt.Errorf("horário inválido")
		}
	}
	if backupDay != "" {
		parsedDay, err := strconv.Atoi(backupDay)
		if err != nil || parsedDay < 0 || parsedDay > 6 {
			return fmt.Errorf("dia da semana inválido")
		}
	}
	return nil
}

func detectCSVDelimiter(reader *bufio.Reader) rune {
	sample, err := reader.Peek(4096)
	if err != nil && len(sample) == 0 {
		return ','
	}

	firstLine := string(sample)
	if idx := strings.IndexAny(firstLine, "\r\n"); idx >= 0 {
		firstLine = firstLine[:idx]
	}

	if strings.Count(firstLine, ";") > strings.Count(firstLine, ",") {
		return ';'
	}

	return ','
}

// isAPI tells if the form came from a React screen, which reads JSON. The rules are the same for both.
func isAPI(c *fiber.Ctx) bool { return strings.HasPrefix(c.Path(), "/api/") }

func renderNodeImport(c *fiber.Ctx, data fiber.Map) error {
	if isAPI(c) {
		problems, _ := data["Errors"].([]string)
		if problems == nil {
			problems = []string{}
		}
		return c.JSON(fiber.Map{"data": fiber.Map{"message": data["Success"], "error": data["Error"], "problems": problems}})
	}
	data["Title"] = "Importar equipamentos"
	data["Username"] = c.Locals("username")
	data["Avatar"] = c.Locals("avatar")
	data["Role"] = c.Locals("role")
	data["CurrentRoute"] = "nodes"
	return c.Render("node_import", data, "base")
}

func (h *FormHandler) nodeGroups() []string {
	var rawGroups []string
	h.DB.Model(&models.Node{}).
		Where("\"group\" IS NOT NULL AND \"group\" != ''").
		Distinct().
		Order("\"group\" asc").
		Pluck("group", &rawGroups)

	seen := make(map[string]bool)
	groups := make([]string, 0, len(rawGroups))
	for _, group := range rawGroups {
		normalized := normalizeNodeGroup(group)
		if normalized == "" || seen[normalized] {
			continue
		}
		seen[normalized] = true
		groups = append(groups, normalized)
	}
	return groups
}

// NodeOptions has what a person can choose when registering a device. It never has a password.
func (h *FormHandler) NodeOptions(c *fiber.Ctx) error {
	type option struct {
		ID         uint   `json:"id"`
		Name       string `json:"name"`
		Username   string `json:"username,omitempty"`
		Frequency  string `json:"frequency,omitempty"`
		BackupHour string `json:"backup_hour,omitempty"`
		BackupDay  string `json:"backup_day,omitempty"`
		Enabled    bool   `json:"enabled"`
		NodeCount  int64  `json:"node_count"`
	}
	credentials, routines, agents := []option{}, []option{}, []option{}
	count := func(column, table string) string {
		return "(SELECT count(*) FROM nodes WHERE nodes." + column + " = " + table + ".id AND nodes.deleted_at IS NULL) AS node_count"
	}
	for _, err := range []error{
		h.DB.Model(&models.Credential{}).Select("id, name, username, " + count("credential_id", "credentials")).Order("name").Scan(&credentials).Error,
		h.DB.Model(&models.BackupRoutine{}).Select("id, name, frequency, backup_hour, backup_day, enabled, " + count("routine_id", "backup_routines")).Order("name").Scan(&routines).Error,
		h.DB.Model(&models.AccessAgent{}).Select("id, name, username").Order("name").Scan(&agents).Error,
	} {
		if err != nil {
			log.Printf("[Node] Failed to list options: %v", err)
			return writeAPIError(c, fiber.StatusInternalServerError, "options_unavailable", "Não foi possível carregar as credenciais e as rotinas.", nil)
		}
	}
	return c.JSON(fiber.Map{"data": fiber.Map{"credentials": credentials, "routines": routines, "agents": agents}})
}

func (h *FormHandler) NewNode(c *fiber.Ctx) error {
	// The list may send a device that was added by hand and will now be collected.
	return h.renderNodeForm(c, models.Node{Name: strings.TrimSpace(c.Query("name")), Vendor: normalizeNodeVendor(c.Query("vendor"))}, "", 0)
}

func (h *FormHandler) EditNode(c *fiber.Ctx) error {
	id := c.Params("id")
	var node models.Node
	if err := h.DB.Where("id = ?", id).First(&node).Error; err != nil {
		return c.Status(404).SendString("Equipamento não encontrado")
	}

	return h.renderNodeForm(c, node, "", 0)
}

// renderNodeForm re-renders the node form with whatever the operator already
// entered, plus a visible error banner. It mirrors renderUserForm,
// renderCredentialForm and renderRoutineForm so a validation failure never
// drops the operator onto a blank error page and loses their input.
func (h *FormHandler) renderNodeForm(c *fiber.Ctx, node models.Node, errMsg string, status int) error {
	if isAPI(c) {
		return writeAPIError(c, status, "validation_error", errMsg, nil)
	}
	if status != 0 {
		c.Status(status)
	}

	var routines []models.BackupRoutine
	h.DB.Find(&routines)

	var credentials []models.Credential
	h.DB.Find(&credentials)

	var agents []models.AccessAgent
	h.DB.Find(&agents)

	groups := h.nodeGroups()

	title := "Novo equipamento com SSH"
	if node.ID != 0 {
		title = "Editar " + node.Name
	}

	return c.Render("node_form", fiber.Map{
		"Title":        title,
		"Username":     c.Locals("username"),
		"Avatar":       c.Locals("avatar"),
		"Role":         c.Locals("role"),
		"CurrentRoute": "nodes",
		"Node":         node,
		"Routines":     routines,
		"Credentials":  credentials,
		"Agents":       agents,
		"Groups":       groups,
		"Error":        errMsg,
	}, "base")
}

func (h *FormHandler) SaveNode(c *fiber.Ctx) error {
	id := c.Params("id")
	var node models.Node
	isEdit := id != ""

	var (
		prevScheduleType string
		prevFrequency    string
		prevBackupHour   string
		prevBackupDay    string
		prevRoutineID    *uint
		prevEnabled      bool
	)

	if isEdit {
		if err := h.DB.Where("id = ?", id).First(&node).Error; err != nil {
			return c.Status(404).SendString("Equipamento não encontrado")
		}
		prevScheduleType = node.ScheduleType
		prevFrequency = node.Frequency
		prevBackupHour = node.BackupHour
		prevBackupDay = node.BackupDay
		prevRoutineID = cloneUintPtr(node.RoutineID)
		prevEnabled = node.Enabled
	}

	node.Name = strings.TrimSpace(c.FormValue("name"))
	node.IP = strings.TrimSpace(c.FormValue("ip"))
	node.Vendor = normalizeNodeVendor(c.FormValue("vendor"))
	node.Username = strings.TrimSpace(c.FormValue("username"))

	if node.Name == "" || node.IP == "" {
		return h.renderNodeForm(c, node, "Informe o nome e o IP do equipamento.", fiber.StatusBadRequest)
	}
	if !supportedNodeVendors[node.Vendor] {
		return h.renderNodeForm(c, node, "Marca inválida.", fiber.StatusBadRequest)
	}

	rawPass := c.FormValue("password")
	if rawPass != "" {
		encPass, err := crypto.Encrypt(rawPass)
		if err != nil {
			return h.renderNodeForm(c, node, "Erro ao criptografar a senha: "+err.Error(), fiber.StatusInternalServerError)
		}
		node.Password = encPass
	}

	port, _ := strconv.Atoi(strings.TrimSpace(c.FormValue("port")))
	if port < 1 || port > 65535 {
		port = 22
	}
	node.Port = port
	node.Group = normalizeNodeGroup(c.FormValue("group"))
	node.Tags = normalizeNodeTags(c.FormValue("tags"))
	node.ScheduleType = strings.ToLower(strings.TrimSpace(c.FormValue("schedule_type")))
	if node.ScheduleType == "" {
		node.ScheduleType = "individual"
	}
	node.Frequency = strings.TrimSpace(c.FormValue("frequency"))
	if node.Frequency == "" {
		node.Frequency = "24"
	}
	node.BackupHour = strings.TrimSpace(c.FormValue("backup_hour"))
	node.BackupDay = strings.TrimSpace(c.FormValue("backup_day"))
	if node.Frequency != "168" {
		// The weekday picker only applies to weekly cadences; clear any
		// leftover value from a previous edit instead of keeping stale data.
		node.BackupDay = ""
	}

	if err := validateNodeSchedule(node.ScheduleType, node.Frequency, node.BackupHour, node.BackupDay); err != nil {
		return h.renderNodeForm(c, node, err.Error()+".", fiber.StatusBadRequest)
	}

	routineID, _ := strconv.Atoi(c.FormValue("routine_id"))
	if routineID > 0 {
		rid := uint(routineID)
		node.RoutineID = &rid
	} else {
		node.RoutineID = nil
	}

	credentialID, _ := strconv.Atoi(c.FormValue("credential_id"))
	if credentialID > 0 {
		cid := uint(credentialID)
		node.CredentialID = &cid
	} else {
		node.CredentialID = nil
	}

	agentID, _ := strconv.Atoi(c.FormValue("access_agent_id"))
	if agentID > 0 {
		aid := uint(agentID)
		node.AccessAgentID = &aid
	} else {
		node.AccessAgentID = nil
	}

	node.Enabled = c.FormValue("enabled") == "on"

	if !isEdit {
		node.AIVisible = c.FormValue("ai_visible") == "on"
		if err := h.DB.Create(&node).Error; err != nil {
			log.Printf("[Node] Failed to save node: %v", err)
			return h.renderNodeForm(c, node, "Não foi possível salvar o equipamento.", fiber.StatusInternalServerError)
		}
	} else {
		scheduleChanged := prevScheduleType != node.ScheduleType ||
			prevFrequency != node.Frequency ||
			prevBackupHour != node.BackupHour ||
			prevBackupDay != node.BackupDay ||
			!sameUintPtr(prevRoutineID, node.RoutineID) ||
			prevEnabled != node.Enabled

		// Update only form-editable fields so concurrent backup runs never lose
		// status, facts, or SSH host key fingerprints.
		updates := map[string]any{
			"name":            node.Name,
			"ip":              node.IP,
			"vendor":          node.Vendor,
			"username":        node.Username,
			"port":            node.Port,
			"group":           node.Group,
			"tags":            node.Tags,
			"schedule_type":   node.ScheduleType,
			"frequency":       node.Frequency,
			"backup_hour":     node.BackupHour,
			"backup_day":      node.BackupDay,
			"routine_id":      node.RoutineID,
			"credential_id":   node.CredentialID,
			"access_agent_id": node.AccessAgentID,
			"enabled":         node.Enabled,
		}
		if rawPass != "" {
			updates["password"] = node.Password
		}

		err := h.DB.Transaction(func(tx *gorm.DB) error {
			if err := tx.Model(&models.Node{}).Where("id = ?", node.ID).Updates(updates).Error; err != nil {
				return err
			}
			if scheduleChanged {
				next := nextRunForNodeSchedule(tx, h.now(), node)
				if err := tx.Model(&models.Node{}).
					Where("id = ? AND next_backup_at IS NOT NULL", node.ID).
					Update("next_backup_at", next).Error; err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			log.Printf("[Node] Failed to save node: %v", err)
			return h.renderNodeForm(c, node, "Não foi possível salvar o equipamento.", fiber.StatusInternalServerError)
		}
	}
	writeAuditLog(h.DB, c, "success", "node", "Equipamento salvo", "node="+node.Name)
	h.nodesChanged()

	if isAPI(c) {
		return c.JSON(fiber.Map{"data": fiber.Map{"id": node.ID}})
	}
	setNotification(c, "Equipamento salvo", "success")
	return c.Redirect("/nodes")
}

func (h *FormHandler) DeleteNodeConfirm(c *fiber.Ctx) error {
	id := c.Params("id")
	var node models.Node
	if err := h.DB.Where("id = ?", id).First(&node).Error; err != nil {
		return c.Status(404).SendString("Equipamento não encontrado")
	}

	return c.Render("node_confirm_delete", fiber.Map{
		"Title":        "Apagar " + node.Name,
		"Username":     c.Locals("username"),
		"Avatar":       c.Locals("avatar"),
		"Role":         c.Locals("role"),
		"CurrentRoute": "nodes",
		"Node":         node,
	}, "base")
}

func (h *FormHandler) DeleteNode(c *fiber.Ctx) error {
	id := c.Params("id")
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("node_id = ?", id).Delete(&models.NodeBackup{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", id).Delete(&models.Node{}).Error
	})
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).SendString("Não foi possível apagar o equipamento")
	}
	writeAuditLog(h.DB, c, "warning", "node", "Coleta por SSH apagada", "node_id="+id)
	h.nodesChanged()

	if c.Get("HX-Request") == "true" {
		setNotification(c, "Equipamento apagado", "success")
		return c.SendString("")
	}

	return c.Redirect("/nodes")
}

// ── Node Import/Export ─────────────────────────────────

func (h *FormHandler) ImportNodesForm(c *fiber.Ctx) error {
	return renderNodeImport(c, fiber.Map{})
}

func (h *FormHandler) ImportNodesCSV(c *fiber.Ctx) error {
	file, err := c.FormFile("csv_file")
	if err != nil {
		return renderNodeImport(c, fiber.Map{"Error": "Nenhum arquivo escolhido."})
	}

	f, err := file.Open()
	if err != nil {
		return c.Status(500).SendString("Erro ao abrir o arquivo")
	}
	defer f.Close()

	bufferedFile := bufio.NewReader(f)
	reader := csv.NewReader(bufferedFile)
	reader.Comma = detectCSVDelimiter(bufferedFile)
	reader.TrimLeadingSpace = true
	reader.LazyQuotes = true
	reader.FieldsPerRecord = -1

	// Read header row
	header, err := reader.Read()
	if err != nil {
		return renderNodeImport(c, fiber.Map{"Error": "O CSV está vazio ou é inválido."})
	}

	// Map header columns to indices
	colMap := make(map[string]int)
	for i, col := range header {
		normalized := normalizeCSVHeader(col)
		if normalized != "" {
			colMap[normalized] = i
		}
	}

	// Validate required columns
	requiredCols := []string{"name", "ip", "vendor"}
	for _, col := range requiredCols {
		if _, ok := colMap[col]; !ok {
			return renderNodeImport(c, fiber.Map{"Error": fmt.Sprintf("Falta a coluna '%s' no CSV.", col)})
		}
	}

	successCount := 0
	errorCount := 0
	warningCount := 0
	rowCount := 0
	var errors []string
	lineNum := 1

	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		lineNum++
		if err != nil {
			errorCount++
			errors = append(errors, fmt.Sprintf("Linha %d: erro de leitura: %v", lineNum, err))
			continue
		}

		getCol := func(name string) string {
			if idx, ok := colMap[name]; ok && idx < len(record) {
				return strings.TrimSpace(record[idx])
			}
			return ""
		}

		blankRow := true
		for _, col := range record {
			if strings.TrimSpace(col) != "" {
				blankRow = false
				break
			}
		}
		if blankRow {
			continue
		}
		rowCount++

		nodeName := getCol("name")
		nodeIP := getCol("ip")
		nodeVendor := normalizeNodeVendor(getCol("vendor"))

		if nodeName == "" || nodeIP == "" || nodeVendor == "" {
			errorCount++
			errors = append(errors, fmt.Sprintf("Linha %d: informe name, vendor e ip.", lineNum))
			continue
		}

		if !supportedNodeVendors[nodeVendor] {
			errorCount++
			errors = append(errors, fmt.Sprintf("Linha %d (%s): marca '%s' não suportada. Use cisco, mikrotik, huawei, juniper ou hillstone.", lineNum, nodeName, getCol("vendor")))
			continue
		}

		port := 22
		if rawPort := getCol("port"); rawPort != "" {
			parsedPort, err := strconv.Atoi(rawPort)
			if err != nil || parsedPort < 1 || parsedPort > 65535 {
				errorCount++
				errors = append(errors, fmt.Sprintf("Linha %d (%s): porta SSH '%s' inválida.", lineNum, nodeName, rawPort))
				continue
			}
			port = parsedPort
		}
		if port == 0 {
			port = 22
		}

		scheduleType := strings.ToLower(getCol("schedule_type"))
		if scheduleType == "" {
			scheduleType = "individual"
		}
		if scheduleType != "individual" && scheduleType != "routine" {
			errorCount++
			errors = append(errors, fmt.Sprintf("Linha %d (%s): schedule_type '%s' inválido. Use individual ou routine.", lineNum, nodeName, getCol("schedule_type")))
			continue
		}

		frequency := getCol("frequency")
		if frequency == "" {
			frequency = "24"
		}
		if !supportedNodeFrequencies[frequency] {
			errorCount++
			errors = append(errors, fmt.Sprintf("Linha %d (%s): frequency '%s' inválida. Use 1, 6, 12, 24 ou 168.", lineNum, nodeName, frequency))
			continue
		}

		backupHour := getCol("backup_hour")
		if backupHour != "" {
			if _, err := time.Parse("15:04", backupHour); err != nil {
				errorCount++
				errors = append(errors, fmt.Sprintf("Linha %d (%s): backup_hour '%s' inválido. Use HH:MM.", lineNum, nodeName, backupHour))
				continue
			}
		}

		backupDay := getCol("backup_day")
		if backupDay != "" {
			parsedDay, err := strconv.Atoi(backupDay)
			if err != nil || parsedDay < 0 || parsedDay > 6 {
				errorCount++
				errors = append(errors, fmt.Sprintf("Linha %d (%s): backup_day '%s' inválido. Use 0-6.", lineNum, nodeName, backupDay))
				continue
			}
		}

		group := normalizeNodeGroup(getCol("group"))

		enabled, ok := parseCSVBool(getCol("enabled"), true)
		if !ok {
			errorCount++
			errors = append(errors, fmt.Sprintf("Linha %d (%s): enabled '%s' inválido. Use true/false, yes/no ou 1/0.", lineNum, nodeName, getCol("enabled")))
			continue
		}

		aiVisible, ok := parseCSVBool(getCol("ai_visible"), false)
		if !ok {
			errorCount++
			errors = append(errors, fmt.Sprintf("Linha %d (%s): ai_visible '%s' inválido. Use true/false, yes/no ou 1/0.", lineNum, nodeName, getCol("ai_visible")))
			continue
		}

		node := models.Node{
			AIVisible:    aiVisible,
			Name:         nodeName,
			Vendor:       nodeVendor,
			IP:           nodeIP,
			Port:         port,
			Username:     getCol("username"),
			Group:        group,
			Tags:         normalizeNodeTags(getCol("tags")),
			ScheduleType: scheduleType,
			Frequency:    frequency,
			BackupHour:   backupHour,
			BackupDay:    backupDay,
			Enabled:      enabled,
		}

		// Encrypt password if provided
		rawPass := getCol("password")
		if rawPass != "" {
			encPass, err := crypto.Encrypt(rawPass)
			if err != nil {
				errorCount++
				errors = append(errors, fmt.Sprintf("Linha %d (%s): erro ao criptografar a senha: %v", lineNum, nodeName, err))
				continue
			}
			node.Password = encPass
		}

		// Resolve Foreign Keys by Name
		credName := getCol("credential_name")
		if credName != "" {
			var cred models.Credential
			if err := h.DB.Where("LOWER(name) = ?", strings.ToLower(credName)).First(&cred).Error; err == nil {
				node.CredentialID = &cred.ID
			} else {
				warningCount++
				errors = append(errors, fmt.Sprintf("Linha %d (%s): credencial '%s' não encontrada; importado sem credencial.", lineNum, nodeName, credName))
			}
		}

		routineName := getCol("routine_name")
		if scheduleType == "routine" || routineName != "" {
			if routineName == "" {
				warningCount++
				errors = append(errors, fmt.Sprintf("Linha %d (%s): schedule_type é routine, mas falta routine_name; importado com horário individual.", lineNum, nodeName))
				node.ScheduleType = "individual"
			} else {
				var routine models.BackupRoutine
				if err := h.DB.Where("LOWER(name) = ?", strings.ToLower(routineName)).First(&routine).Error; err == nil {
					node.RoutineID = &routine.ID
					node.ScheduleType = "routine"
				} else {
					warningCount++
					errors = append(errors, fmt.Sprintf("Linha %d (%s): rotina '%s' não encontrada; importado com horário individual.", lineNum, nodeName, routineName))
					node.ScheduleType = "individual"
				}
			}
		}

		agentName := getCol("agent_name")
		if agentName != "" {
			var agent models.AccessAgent
			if err := h.DB.Where("LOWER(name) = ?", strings.ToLower(agentName)).First(&agent).Error; err == nil {
				node.AccessAgentID = &agent.ID
			} else {
				warningCount++
				errors = append(errors, fmt.Sprintf("Linha %d (%s): agente de acesso '%s' não encontrado.", lineNum, nodeName, agentName))
			}
		}

		if err := h.DB.Create(&node).Error; err != nil {
			errorCount++
			errors = append(errors, fmt.Sprintf("Linha %d (%s): %v", lineNum, nodeName, err))
			continue
		}

		successCount++
	}

	if successCount > 0 {
		h.nodesChanged()
	}
	issueCount := errorCount + warningCount
	if rowCount == 0 {
		return renderNodeImport(c, fiber.Map{"Error": "Nenhum equipamento no CSV."})
	}

	if successCount == 0 {
		return renderNodeImport(c, fiber.Map{
			"Error":      "Nenhum equipamento foi importado. Veja os erros abaixo.",
			"ErrorCount": issueCount,
			"Errors":     errors,
		})
	}

	return renderNodeImport(c, fiber.Map{
		"Success":    fmt.Sprintf("%d equipamentos importados.", successCount),
		"ErrorCount": issueCount,
		"Errors":     errors,
	})
}

// ── User Forms ─────────────────────────────────────────

func (h *FormHandler) renderUserForm(c *fiber.Ctx, user models.User, errMsg string, status int) error {
	if status != 0 {
		c.Status(status)
	}

	title := "Novo usuário"
	if user.ID != 0 {
		title = "Editar " + user.Username
	}

	var adminCount int64
	h.DB.Model(&models.User{}).Where("role = ?", "Administrator").Count(&adminCount)

	return c.Render("user_form", fiber.Map{
		"Title":        title,
		"Username":     c.Locals("username"),
		"Avatar":       c.Locals("avatar"),
		"Role":         c.Locals("role"),
		"CurrentRoute": "users",
		"ActiveTab":    "users",
		"EditUser":     user,
		"IsEdit":       user.ID != 0,
		"IsSelf":       fmt.Sprintf("%v", user.ID) == fmt.Sprintf("%v", c.Locals("user_id")),
		"AdminCount":   adminCount,
		"Error":        errMsg,
	}, "base")
}

func (h *FormHandler) NewUser(c *fiber.Ctx) error {
	return h.renderUserForm(c, models.User{Role: access.RoleViewer}, "", 0)
}

func (h *FormHandler) EditUser(c *fiber.Ctx) error {
	id := c.Params("id")
	var user models.User
	if err := h.DB.Where("id = ?", id).First(&user).Error; err != nil {
		return c.Status(404).SendString("Usuário não encontrado")
	}

	return h.renderUserForm(c, user, "", 0)
}

func (h *FormHandler) SaveUser(c *fiber.Ctx) error {
	userMutationMu.Lock()
	defer userMutationMu.Unlock()
	id := c.Params("id")
	var user models.User

	if id != "" {
		if err := h.DB.Where("id = ?", id).First(&user).Error; err != nil {
			return c.Status(404).SendString("Usuário não encontrado")
		}
	}

	user.Username = strings.TrimSpace(c.FormValue("username"))
	user.Email = strings.TrimSpace(c.FormValue("email"))
	user.Role = strings.TrimSpace(c.FormValue("role"))
	if user.Role == "" {
		user.Role = "Viewer"
	}

	if user.Username == "" {
		return h.renderUserForm(c, user, "Informe o usuário.", fiber.StatusBadRequest)
	}
	if !access.ValidRole(user.Role) {
		return h.renderUserForm(c, user, "Perfil inválido.", fiber.StatusBadRequest)
	}
	if strings.ContainsAny(user.Username, " \t\r\n") {
		return h.renderUserForm(c, user, "O usuário não pode ter espaços.", fiber.StatusBadRequest)
	}
	if user.Email != "" {
		if _, err := mail.ParseAddress(user.Email); err != nil {
			return h.renderUserForm(c, user, "Informe um e-mail válido.", fiber.StatusBadRequest)
		}
	}

	var duplicateCount int64
	duplicateQuery := h.DB.Model(&models.User{}).Where("LOWER(username) = ?", strings.ToLower(user.Username))
	if user.ID != 0 {
		duplicateQuery = duplicateQuery.Where("id <> ?", user.ID)
	}
	duplicateQuery.Count(&duplicateCount)
	if duplicateCount > 0 {
		return h.renderUserForm(c, user, "Já existe um usuário com esse nome.", fiber.StatusBadRequest)
	}

	rawPass := c.FormValue("password")
	if rawPass == "" && user.Password == "" {
		return h.renderUserForm(c, user, "Informe uma senha para o novo usuário.", fiber.StatusBadRequest)
	}
	if rawPass != "" {
		if len(rawPass) < 8 {
			return h.renderUserForm(c, user, "A senha precisa ter pelo menos 8 caracteres.", fiber.StatusBadRequest)
		}
		if len(rawPass) > maxPasswordBytes {
			return h.renderUserForm(c, user, passwordTooLong, fiber.StatusBadRequest)
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(rawPass), bcrypt.DefaultCost)
		if err != nil {
			return h.renderUserForm(c, user, "Erro ao proteger a senha.", fiber.StatusInternalServerError)
		}
		user.Password = string(hash)
	}

	isSelf := fmt.Sprintf("%v", user.ID) == fmt.Sprintf("%v", c.Locals("user_id"))
	if isSelf && user.Role != access.RoleAdministrator {
		return h.renderUserForm(c, user, "Você não pode tirar o seu próprio acesso de administrador.", fiber.StatusBadRequest)
	}

	if user.ID != 0 && user.Role != access.RoleAdministrator {
		var existing models.User
		if err := h.DB.Select("id", "role").First(&existing, user.ID).Error; err == nil && existing.Role == access.RoleAdministrator {
			var otherAdmins int64
			h.DB.Model(&models.User{}).Where("role = ? AND id <> ?", access.RoleAdministrator, user.ID).Count(&otherAdmins)
			if otherAdmins == 0 {
				return h.renderUserForm(c, user, "Precisa ficar pelo menos um administrador.", fiber.StatusBadRequest)
			}
		}
	}

	user.SessionVersion++
	// The verification has its own actions, and a code may be used while this form is open.
	if err := h.DB.Omit("TOTPSecret", "TOTPEnabled", "TOTPLastStep", "RecoveryCodes").Save(&user).Error; err != nil {
		log.Printf("[User] Failed to save user: %v", err)
		return h.renderUserForm(c, user, "Não foi possível salvar o usuário.", fiber.StatusInternalServerError)
	}
	writeAuditLog(h.DB, c, "success", "user", "Usuário salvo", "username="+user.Username+" role="+user.Role)

	if isSelf {
		sess, err := h.Store.Get(c)
		if err == nil {
			if rawPass != "" {
				if err := sess.Regenerate(); err != nil {
					return c.SendStatus(fiber.StatusInternalServerError)
				}
			}
			sess.Set("username", user.Username)
			sess.Set("role", user.Role)
			sess.Set("session_version", user.SessionVersion)
			sess.Set("avatar", user.Avatar)
			if err := sess.Save(); err != nil {
				return h.renderUserForm(c, user, "Usuário salvo, mas a sessão não foi atualizada.", fiber.StatusInternalServerError)
			}
		}
	}

	setNotification(c, "Usuário salvo", "success")
	return c.Redirect("/settings/users")
}

func (h *FormHandler) DeleteUser(c *fiber.Ctx) error {
	userMutationMu.Lock()
	defer userMutationMu.Unlock()
	id := c.Params("id")
	if c.Locals("user_id") != nil {
		localId := fmt.Sprintf("%v", c.Locals("user_id"))
		if id == localId {
			if c.Get("HX-Request") == "true" {
				setNotification(c, "Você não pode apagar o seu próprio usuário.", "error")
				c.Set("HX-Reswap", "none")
				return c.SendString("")
			}
			return c.Status(400).SendString("Você não pode apagar o seu próprio usuário")
		}
	}

	var user models.User
	if err := h.DB.Where("id = ?", id).First(&user).Error; err != nil {
		if c.Get("HX-Request") == "true" {
			setNotification(c, "Usuário não encontrado", "error")
			c.Set("HX-Reswap", "none")
			return c.SendString("")
		}
		return c.Status(404).SendString("Usuário não encontrado")
	}

	if user.Role == access.RoleAdministrator {
		var adminCount int64
		h.DB.Model(&models.User{}).Where("role = ?", access.RoleAdministrator).Count(&adminCount)
		if adminCount <= 1 {
			if c.Get("HX-Request") == "true" {
				setNotification(c, "Precisa ficar pelo menos um administrador.", "error")
				c.Set("HX-Reswap", "none")
				return c.SendString("")
			}
			return c.Status(fiber.StatusConflict).SendString("Precisa ficar pelo menos um administrador")
		}
	}

	if err := h.DB.Delete(&user).Error; err != nil {
		if c.Get("HX-Request") == "true" {
			setNotification(c, "Não foi possível apagar o usuário", "error")
			c.Set("HX-Reswap", "none")
			return c.SendString("")
		}
		return c.Status(500).SendString("Não foi possível apagar o usuário")
	}
	writeAuditLog(h.DB, c, "warning", "user", "Usuário apagado", "username="+user.Username)

	if c.Get("HX-Request") == "true" {
		setNotification(c, "Usuário apagado", "success")
		return c.SendString("")
	}

	return c.Redirect("/settings/users")
}

// ── Credential Forms ───────────────────────────────────

func (h *FormHandler) renderCredentialForm(c *fiber.Ctx, credential models.Credential, errMsg string, status int) error {
	if status != 0 {
		c.Status(status)
	}

	if credential.ID != 0 {
		h.DB.Where("credential_id = ?", credential.ID).Order("name asc").Find(&credential.Nodes)
	}

	title := "Nova credencial"
	if credential.ID != 0 {
		title = "Editar " + credential.Name
	}

	return c.Render("credential_form", fiber.Map{
		"Title":        title,
		"Username":     c.Locals("username"),
		"Avatar":       c.Locals("avatar"),
		"Role":         c.Locals("role"),
		"CurrentRoute": "credentials",
		"ActiveTab":    "credentials",
		"Credential":   credential,
		"IsEdit":       credential.ID != 0,
		"Error":        errMsg,
	}, "base")
}

func (h *FormHandler) NewCredential(c *fiber.Ctx) error {
	return h.renderCredentialForm(c, models.Credential{}, "", 0)
}

func (h *FormHandler) EditCredential(c *fiber.Ctx) error {
	id := c.Params("id")
	var credential models.Credential
	if err := h.DB.Preload("Nodes", func(db *gorm.DB) *gorm.DB {
		return db.Order("name asc")
	}).Where("id = ?", id).First(&credential).Error; err != nil {
		return c.Status(404).SendString("Credencial não encontrada")
	}

	return h.renderCredentialForm(c, credential, "", 0)
}

func (h *FormHandler) SaveCredential(c *fiber.Ctx) error {
	id := c.Params("id")
	var credential models.Credential

	if id != "" {
		if err := h.DB.Where("id = ?", id).First(&credential).Error; err != nil {
			return c.Status(404).SendString("Credencial não encontrada")
		}
	}

	credential.Name = strings.TrimSpace(c.FormValue("name"))
	credential.Username = strings.TrimSpace(c.FormValue("username"))

	if credential.Name == "" {
		return h.renderCredentialForm(c, credential, "Informe o nome da credencial.", fiber.StatusBadRequest)
	}
	if credential.Username == "" {
		return h.renderCredentialForm(c, credential, "Informe o usuário.", fiber.StatusBadRequest)
	}

	var duplicateCount int64
	duplicateQuery := h.DB.Model(&models.Credential{}).Where("LOWER(name) = ?", strings.ToLower(credential.Name))
	if credential.ID != 0 {
		duplicateQuery = duplicateQuery.Where("id <> ?", credential.ID)
	}
	duplicateQuery.Count(&duplicateCount)
	if duplicateCount > 0 {
		return h.renderCredentialForm(c, credential, "Já existe uma credencial com esse nome.", fiber.StatusBadRequest)
	}

	rawPass := c.FormValue("password")
	if rawPass == "" && credential.Password == "" {
		return h.renderCredentialForm(c, credential, "Informe a senha da nova credencial.", fiber.StatusBadRequest)
	}
	if rawPass != "" {
		encPass, err := crypto.Encrypt(rawPass)
		if err != nil {
			return h.renderCredentialForm(c, credential, "Erro ao criptografar a senha: "+err.Error(), fiber.StatusInternalServerError)
		}
		credential.Password = encPass
	}

	if err := h.DB.Save(&credential).Error; err != nil {
		log.Printf("[Credential] Failed to save credential: %v", err)
		return h.renderCredentialForm(c, credential, "Não foi possível salvar a credencial.", fiber.StatusInternalServerError)
	}
	writeAuditLog(h.DB, c, "success", "credential", "Credencial SSH salva", "name="+credential.Name)

	setNotification(c, "Credencial salva", "success")
	return c.Redirect("/settings/credentials")
}

func (h *FormHandler) DeleteCredential(c *fiber.Ctx) error {
	id := c.Params("id")
	var credential models.Credential
	if err := h.DB.Where("id = ?", id).First(&credential).Error; err != nil {
		if c.Get("HX-Request") == "true" {
			setNotification(c, "Credencial não encontrada", "error")
			c.Set("HX-Reswap", "none")
			return c.SendString("")
		}
		return c.Status(404).SendString("Credencial não encontrada")
	}

	var linkedNodes int64
	h.DB.Model(&models.Node{}).Where("credential_id = ?", credential.ID).Count(&linkedNodes)
	if linkedNodes > 0 {
		message := fmt.Sprintf("%d equipamento(s) usam esta credencial. Troque a credencial deles antes de apagar.", linkedNodes)
		if c.Get("HX-Request") == "true" {
			setNotification(c, message, "error")
			c.Set("HX-Reswap", "none")
			return c.SendString("")
		}
		return c.Status(fiber.StatusConflict).SendString(message)
	}

	if err := h.DB.Delete(&credential).Error; err != nil {
		if c.Get("HX-Request") == "true" {
			setNotification(c, "Não foi possível apagar a credencial", "error")
			c.Set("HX-Reswap", "none")
			return c.SendString("")
		}
		return c.Status(500).SendString("Não foi possível apagar a credencial")
	}
	writeAuditLog(h.DB, c, "warning", "credential", "Credencial SSH apagada", "name="+credential.Name)

	if c.Get("HX-Request") == "true" {
		setNotification(c, "Credencial apagada", "success")
		return c.SendString("")
	}

	return c.Redirect("/settings/credentials")
}

// ── Routine Forms ──────────────────────────────────────

func (h *FormHandler) renderRoutineForm(c *fiber.Ctx, routine models.BackupRoutine, errMsg string, status int) error {
	if status != 0 {
		c.Status(status)
	}

	if routine.ID != 0 {
		h.DB.Where("routine_id = ?", routine.ID).Order("name asc").Find(&routine.Nodes)
	}

	title := "Nova rotina"
	if routine.ID != 0 {
		title = "Editar " + routine.Name
	}

	return c.Render("routine_form", fiber.Map{
		"Title":        title,
		"Username":     c.Locals("username"),
		"Avatar":       c.Locals("avatar"),
		"Role":         c.Locals("role"),
		"CurrentRoute": "routines",
		"ActiveTab":    "routines",
		"Routine":      routine,
		"IsEdit":       routine.ID != 0,
		"Error":        errMsg,
	}, "base")
}

func (h *FormHandler) NewRoutine(c *fiber.Ctx) error {
	return h.renderRoutineForm(c, models.BackupRoutine{Frequency: "24", BackupHour: "02:00", Enabled: true}, "", 0)
}

func (h *FormHandler) EditRoutine(c *fiber.Ctx) error {
	id := c.Params("id")
	var routine models.BackupRoutine
	if err := h.DB.Preload("Nodes", func(db *gorm.DB) *gorm.DB {
		return db.Order("name asc")
	}).Where("id = ?", id).First(&routine).Error; err != nil {
		return c.Status(404).SendString("Rotina não encontrada")
	}

	return h.renderRoutineForm(c, routine, "", 0)
}

func (h *FormHandler) SaveRoutine(c *fiber.Ctx) error {
	id := c.Params("id")
	var routine models.BackupRoutine
	isEdit := id != ""

	var (
		prevFrequency  string
		prevBackupHour string
		prevBackupDay  string
		prevEnabled    bool
	)

	if isEdit {
		if err := h.DB.Where("id = ?", id).First(&routine).Error; err != nil {
			return c.Status(404).SendString("Rotina não encontrada")
		}
		prevFrequency = routine.Frequency
		prevBackupHour = routine.BackupHour
		prevBackupDay = routine.BackupDay
		prevEnabled = routine.Enabled
	}

	routine.Name = strings.TrimSpace(c.FormValue("name"))
	routine.Description = strings.TrimSpace(c.FormValue("description"))
	routine.Frequency = strings.TrimSpace(c.FormValue("frequency"))
	if routine.Frequency == "" {
		routine.Frequency = "24"
	}
	routine.BackupHour = strings.TrimSpace(c.FormValue("backup_hour"))
	routine.BackupDay = strings.TrimSpace(c.FormValue("backup_day"))
	if routine.Frequency != "168" {
		// The weekday picker only applies to weekly cadences; clear any
		// leftover value from a previous edit instead of keeping stale data.
		routine.BackupDay = ""
	}
	routine.Enabled = c.FormValue("enabled") == "on"

	if routine.Name == "" {
		return h.renderRoutineForm(c, routine, "Informe o nome da rotina.", fiber.StatusBadRequest)
	}
	if !supportedNodeFrequencies[routine.Frequency] {
		return h.renderRoutineForm(c, routine, "Frequência inválida.", fiber.StatusBadRequest)
	}
	if routine.BackupHour != "" {
		if _, err := time.Parse("15:04", routine.BackupHour); err != nil {
			return h.renderRoutineForm(c, routine, "O horário precisa estar no formato HH:MM.", fiber.StatusBadRequest)
		}
	}
	if routine.BackupDay != "" {
		parsedDay, err := strconv.Atoi(routine.BackupDay)
		if err != nil || parsedDay < 0 || parsedDay > 6 {
			return h.renderRoutineForm(c, routine, "O dia precisa ser de segunda a domingo.", fiber.StatusBadRequest)
		}
	}

	var duplicateCount int64
	duplicateQuery := h.DB.Model(&models.BackupRoutine{}).Where("LOWER(name) = ?", strings.ToLower(routine.Name))
	if routine.ID != 0 {
		duplicateQuery = duplicateQuery.Where("id <> ?", routine.ID)
	}
	duplicateQuery.Count(&duplicateCount)
	if duplicateCount > 0 {
		return h.renderRoutineForm(c, routine, "Já existe uma rotina com esse nome.", fiber.StatusBadRequest)
	}

	scheduleChanged := isEdit && (prevFrequency != routine.Frequency ||
		prevBackupHour != routine.BackupHour ||
		prevBackupDay != routine.BackupDay ||
		prevEnabled != routine.Enabled)

	if err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&routine).Error; err != nil {
			return err
		}
		if scheduleChanged {
			next := scheduler.NextRunForSchedule(h.now(), routine.Frequency, routine.BackupHour, routine.BackupDay)
			if err := tx.Model(&models.Node{}).
				Where("schedule_type = ? AND routine_id = ? AND next_backup_at IS NOT NULL", "routine", routine.ID).
				Update("next_backup_at", next).Error; err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		log.Printf("[Routine] Failed to save routine: %v", err)
		return h.renderRoutineForm(c, routine, "Não foi possível salvar a rotina.", fiber.StatusInternalServerError)
	}
	writeAuditLog(h.DB, c, "success", "routine", "Rotina de backup salva", "name="+routine.Name)

	setNotification(c, "Rotina salva", "success")
	return c.Redirect("/settings/routines")
}

func (h *FormHandler) DeleteRoutine(c *fiber.Ctx) error {
	id := c.Params("id")
	var routine models.BackupRoutine
	if err := h.DB.Where("id = ?", id).First(&routine).Error; err != nil {
		if c.Get("HX-Request") == "true" {
			setNotification(c, "Rotina não encontrada", "error")
			c.Set("HX-Reswap", "none")
			return c.SendString("")
		}
		return c.Status(404).SendString("Rotina não encontrada")
	}

	var linkedNodes int64
	h.DB.Model(&models.Node{}).Where("routine_id = ?", routine.ID).Count(&linkedNodes)
	if linkedNodes > 0 {
		message := fmt.Sprintf("%d equipamento(s) usam esta rotina. Mude-os de rotina antes de apagar.", linkedNodes)
		if c.Get("HX-Request") == "true" {
			setNotification(c, message, "error")
			c.Set("HX-Reswap", "none")
			return c.SendString("")
		}
		return c.Status(fiber.StatusConflict).SendString(message)
	}

	if err := h.DB.Delete(&routine).Error; err != nil {
		if c.Get("HX-Request") == "true" {
			setNotification(c, "Não foi possível apagar a rotina", "error")
			c.Set("HX-Reswap", "none")
			return c.SendString("")
		}
		return c.Status(500).SendString("Não foi possível apagar a rotina")
	}
	writeAuditLog(h.DB, c, "warning", "routine", "Rotina de backup apagada", "name="+routine.Name)

	if c.Get("HX-Request") == "true" {
		setNotification(c, "Rotina apagada", "success")
		return c.SendString("")
	}

	return c.Redirect("/settings/routines")
}

// ── Settings Save (SFTP) ───────────────────────────────

func normalizeSFTPPath(value string) string {
	value = strings.TrimSpace(strings.ReplaceAll(value, "\\", "/"))
	if value == "" {
		return "/"
	}
	if !strings.HasPrefix(value, "/") {
		value = "/" + value
	}
	return path.Clean(value)
}

func (h *FormHandler) sftpStatusStats(settings models.SftpSettings) SftpStatusStats {
	stats := SftpStatusStats{
		Enabled:     settings.Enabled,
		HasPassword: strings.TrimSpace(settings.Password) != "",
		LastStatus:  settings.LastExportStatus,
	}
	if stats.LastStatus == "" {
		stats.LastStatus = "never"
	}
	stats.Configured = strings.TrimSpace(settings.Host) != "" && strings.TrimSpace(settings.Username) != "" && stats.HasPassword
	h.DB.Model(&models.NodeBackup{}).Where("status = ? AND exported = ?", "success", false).Count(&stats.PendingBackups)
	h.DB.Model(&models.NodeBackup{}).Where("status = ? AND exported = ?", "success", false).Distinct("node_id").Count(&stats.PendingNodes)
	h.DB.Model(&models.NodeBackup{}).Where("status = ? AND exported = ?", "success", true).Count(&stats.ExportedBackups)
	return stats
}

func (h *FormHandler) renderSFTPSettings(c *fiber.Ctx, settings models.SftpSettings, errMsg string, status int) error {
	if status != 0 {
		c.Status(status)
	}

	return c.Render("settings", fiber.Map{
		"Title":        "Configuração do SFTP",
		"Username":     c.Locals("username"),
		"Avatar":       c.Locals("avatar"),
		"Role":         c.Locals("role"),
		"CurrentRoute": "sftp",
		"ActiveTab":    "sftp",
		"Sftp":         settings,
		"SftpStats":    h.sftpStatusStats(settings),
		"Error":        errMsg,
	}, "base")
}

func validateSFTPSettings(settings models.SftpSettings, requireConnection bool) error {
	if settings.Port < 1 || settings.Port > 65535 {
		return fmt.Errorf("a porta do SFTP precisa ser de 1 a 65535")
	}
	if settings.SyncTime != "" {
		if _, err := time.Parse("15:04", settings.SyncTime); err != nil {
			return fmt.Errorf("o horário do envio precisa estar no formato HH:MM")
		}
	}
	if requireConnection || settings.Enabled {
		if strings.TrimSpace(settings.Host) == "" {
			return fmt.Errorf("informe o servidor SFTP")
		}
		if strings.ContainsAny(settings.Host, " \t\r\n") {
			return fmt.Errorf("o servidor SFTP não pode ter espaços")
		}
		if strings.TrimSpace(settings.Username) == "" {
			return fmt.Errorf("informe o usuário do SFTP")
		}
		if strings.TrimSpace(settings.Password) == "" {
			return fmt.Errorf("informe a senha do SFTP")
		}
	}
	return nil
}

func (h *FormHandler) SaveSettings(c *fiber.Ctx) error {
	var settings models.SftpSettings
	if err := h.DB.First(&settings).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).SendString("Não foi possível carregar o SFTP")
	}
	previousHost := settings.Host
	previousPort := settings.Port

	settings.Host = strings.TrimSpace(c.FormValue("host"))
	port, err := strconv.Atoi(strings.TrimSpace(c.FormValue("port")))
	if err != nil || port == 0 {
		port = 22
	}
	settings.Port = port
	if !strings.EqualFold(previousHost, settings.Host) || previousPort != settings.Port {
		settings.HostFingerprint = ""
	}
	settings.Username = strings.TrimSpace(c.FormValue("username"))

	rawPass := c.FormValue("password")
	if rawPass != "" {
		encPass, err := crypto.Encrypt(rawPass)
		if err != nil {
			return h.renderSFTPSettings(c, settings, "Erro ao criptografar a senha: "+err.Error(), fiber.StatusInternalServerError)
		}
		settings.Password = encPass
	}

	settings.Path = normalizeSFTPPath(c.FormValue("path"))
	settings.Enabled = c.FormValue("enabled") == "on"
	settings.SyncTime = strings.TrimSpace(c.FormValue("sync_time"))
	if settings.SyncTime == "" {
		settings.SyncTime = "23:00"
	}

	if err := validateSFTPSettings(settings, false); err != nil {
		return h.renderSFTPSettings(c, settings, err.Error(), fiber.StatusBadRequest)
	}

	if err := h.DB.Save(&settings).Error; err != nil {
		log.Printf("[SFTP] Failed to save settings: %v", err)
		return h.renderSFTPSettings(c, settings, "Não foi possível salvar o SFTP.", fiber.StatusInternalServerError)
	}
	writeAuditLog(h.DB, c, "success", "system", "SFTP atualizado", "host="+settings.Host)
	setNotification(c, "SFTP salvo", "success")
	return c.Redirect("/settings/sftp")
}

func (h *FormHandler) TestSFTPConnection(c *fiber.Ctx) error {
	var settings models.SftpSettings

	// We populate from form, but fallback to DB for password if empty
	if err := h.DB.First(&settings).Error; err != nil {
		setNotification(c, "Falha na conexão: não foi possível carregar o SFTP", "error")
		return c.SendStatus(fiber.StatusOK)
	}
	previousHost := settings.Host
	previousPort := settings.Port

	settings.Host = strings.TrimSpace(c.FormValue("host"))
	port, err := strconv.Atoi(strings.TrimSpace(c.FormValue("port")))
	if err != nil || port == 0 {
		port = 22
	}
	settings.Port = port
	if !strings.EqualFold(previousHost, settings.Host) || previousPort != settings.Port {
		setNotification(c, "Salve o endereço do servidor antes de testar", "warning")
		return c.SendStatus(fiber.StatusOK)
	}
	settings.Username = strings.TrimSpace(c.FormValue("username"))
	settings.Path = normalizeSFTPPath(c.FormValue("path"))
	settings.SyncTime = strings.TrimSpace(c.FormValue("sync_time"))

	rawPass := c.FormValue("password")
	if rawPass != "" {
		settings.Password, err = crypto.Encrypt(rawPass)
		if err != nil {
			setNotification(c, "Falha na conexão: não foi possível proteger a senha informada", "error")
			return c.SendStatus(fiber.StatusOK)
		}
	}

	if err := validateSFTPSettings(settings, true); err != nil {
		setNotification(c, "Falha na conexão: "+err.Error(), "error")
		return c.SendStatus(200)
	}

	err = h.Sftp.TestConnection(&settings)
	if err != nil {
		setNotification(c, fmt.Sprintf("Falha na conexão: %v", err), "error")
		return c.SendStatus(200)
	}

	setNotification(c, "Conectou! A pasta foi conferida.", "success")
	return c.SendStatus(200)
}

// ── Profile ────────────────────────────────────────────

const maxAvatarSize = 2 * 1024 * 1024

type avatarUpload struct {
	data []byte
	ext  string
}

func readAvatarUpload(c *fiber.Ctx) (*avatarUpload, error) {
	form, err := c.MultipartForm()
	if err != nil {
		return nil, fmt.Errorf("formulário inválido")
	}
	files := form.File["avatar"]
	if len(files) == 0 || files[0].Size == 0 {
		return nil, nil
	}
	fileHeader := files[0]
	if fileHeader.Size > maxAvatarSize {
		return nil, fmt.Errorf("a foto pode ter até 2 MB")
	}

	file, err := fileHeader.Open()
	if err != nil {
		return nil, fmt.Errorf("não foi possível ler a foto")
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, maxAvatarSize+1))
	if err != nil || len(data) > maxAvatarSize {
		return nil, fmt.Errorf("não foi possível ler a foto")
	}

	var ext string
	switch http.DetectContentType(data) {
	case "image/jpeg":
		ext = ".jpg"
	case "image/png":
		ext = ".png"
	default:
		return nil, fmt.Errorf("a foto precisa ser JPEG ou PNG")
	}

	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width < 32 || config.Height < 32 || config.Width > 4096 || config.Height > 4096 {
		return nil, fmt.Errorf("a foto precisa ter de 32 a 4096 pixels")
	}

	return &avatarUpload{data: data, ext: ext}, nil
}

func storeAvatar(userID uint, upload *avatarUpload) (string, error) {
	directory := filepath.Join("static", "uploads", "avatars")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return "", fmt.Errorf("não foi possível preparar a pasta das fotos")
	}
	filename := fmt.Sprintf("user-%d-%d%s", userID, time.Now().UnixNano(), upload.ext)
	if err := os.WriteFile(filepath.Join(directory, filename), upload.data, 0o644); err != nil {
		return "", fmt.Errorf("não foi possível salvar a foto")
	}
	return "/static/uploads/avatars/" + filename, nil
}

func removeStoredAvatar(avatarPath string) {
	const prefix = "/static/uploads/avatars/"
	if !strings.HasPrefix(avatarPath, prefix) {
		return
	}
	filename := filepath.Base(strings.TrimPrefix(avatarPath, prefix))
	if filename == "." || filename == "" {
		return
	}
	if err := os.Remove(filepath.Join("static", "uploads", "avatars", filename)); err != nil && !os.IsNotExist(err) {
		// Avatar cleanup is best-effort and must not roll back a valid profile update.
		return
	}
}

func (h *FormHandler) renderProfileForm(c *fiber.Ctx, user models.User, errMsg string, status int) error {
	if status != 0 {
		c.Status(status)
	}
	role, _ := c.Locals("role").(string)
	return c.Render("settings", fiber.Map{
		"Title":               "Meu perfil",
		"Username":            c.Locals("username"),
		"Avatar":              c.Locals("avatar"),
		"Role":                role,
		"CurrentRoute":        "profile",
		"ActiveTab":           "profile",
		"ProfileUser":         user,
		"Error":               errMsg,
		"CanManageUsers":      access.Allows(role, access.ManageUsers),
		"CanManageOperations": access.Allows(role, access.ManageOperations),
		"CanManageSystem":     access.Allows(role, access.ManageSystem),
		"CanExportBackups":    access.Allows(role, access.ExportBackups),
		"CanViewAudit":        access.Allows(role, access.ViewAudit),
	}, "base")
}

func (h *FormHandler) SaveProfile(c *fiber.Ctx) error {
	userMutationMu.Lock()
	defer userMutationMu.Unlock()
	userID := c.Locals("user_id")
	var user models.User
	if err := h.DB.First(&user, userID).Error; err != nil {
		return c.Status(404).SendString("Usuário não encontrado")
	}
	if version, ok := c.Locals("session_version").(uint64); !ok || version != user.SessionVersion {
		return c.SendStatus(fiber.StatusUnauthorized)
	}
	expectedVersion := user.SessionVersion
	oldAvatar := user.Avatar
	newAvatar := ""

	user.Username = strings.TrimSpace(c.FormValue("username"))
	user.Email = strings.TrimSpace(c.FormValue("email"))
	if user.Username == "" {
		return h.renderProfileForm(c, user, "Informe o usuário.", fiber.StatusBadRequest)
	}
	if strings.ContainsAny(user.Username, " \t\r\n") {
		return h.renderProfileForm(c, user, "O usuário não pode ter espaços.", fiber.StatusBadRequest)
	}
	if user.Email != "" {
		if _, err := mail.ParseAddress(user.Email); err != nil {
			return h.renderProfileForm(c, user, "Informe um e-mail válido.", fiber.StatusBadRequest)
		}
	}

	var duplicateCount int64
	h.DB.Model(&models.User{}).
		Where("LOWER(username) = ? AND id <> ?", strings.ToLower(user.Username), user.ID).
		Count(&duplicateCount)
	if duplicateCount > 0 {
		return h.renderProfileForm(c, user, "Já existe um usuário com esse nome.", fiber.StatusConflict)
	}

	upload, err := readAvatarUpload(c)
	if err != nil {
		return h.renderProfileForm(c, user, err.Error(), fiber.StatusBadRequest)
	}
	if c.FormValue("remove_avatar") == "1" {
		user.Avatar = ""
	}
	if upload != nil {
		avatarPath, err := storeAvatar(user.ID, upload)
		if err != nil {
			return h.renderProfileForm(c, user, err.Error(), fiber.StatusInternalServerError)
		}
		user.Avatar = avatarPath
		newAvatar = avatarPath
	}

	rawPass := c.FormValue("password")
	if rawPass != "" {
		if len(rawPass) < 8 {
			removeStoredAvatar(newAvatar)
			return h.renderProfileForm(c, user, "A nova senha precisa ter pelo menos 8 caracteres.", fiber.StatusBadRequest)
		}
		if len(rawPass) > maxPasswordBytes {
			removeStoredAvatar(newAvatar)
			return h.renderProfileForm(c, user, passwordTooLong, fiber.StatusBadRequest)
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(rawPass), bcrypt.DefaultCost)
		if err != nil {
			removeStoredAvatar(newAvatar)
			return h.renderProfileForm(c, user, "Erro ao proteger a senha.", fiber.StatusInternalServerError)
		}
		user.Password = string(hash)
	}

	updates := map[string]any{"username": user.Username, "email": user.Email, "avatar": user.Avatar}
	if rawPass != "" {
		updates["password"] = user.Password
		user.SessionVersion++
		updates["session_version"] = user.SessionVersion
	}
	result := h.DB.Model(&models.User{}).Where("id = ? AND session_version = ?", user.ID, expectedVersion).Updates(updates)
	if result.Error != nil || result.RowsAffected != 1 {
		removeStoredAvatar(newAvatar)
		return h.renderProfileForm(c, user, "Não foi possível salvar o perfil.", fiber.StatusInternalServerError)
	}
	if oldAvatar != "" && oldAvatar != user.Avatar {
		removeStoredAvatar(oldAvatar)
	}
	writeAuditLog(h.DB, c, "success", "user", "Perfil atualizado", "username="+user.Username)

	// Update session with new info
	sess, err := h.Store.Get(c)
	if err == nil {
		if rawPass != "" {
			if err := sess.Regenerate(); err != nil {
				return c.SendStatus(fiber.StatusInternalServerError)
			}
		}
		sess.Set("session_version", user.SessionVersion)
		sess.Set("username", user.Username)
		sess.Set("avatar", user.Avatar)
		if err := sess.Save(); err != nil {
			return c.Status(500).SendString("Erro ao salvar a sessão")
		}
	}

	setNotification(c, "Perfil atualizado", "success")
	return c.Redirect("/settings/profile")
}

// ── Export ──────────────────────────────────────────────

func (h *FormHandler) ExportBackup(c *fiber.Ctx) error {
	backupID := c.Params("backup_id")
	var backup models.NodeBackup
	if err := h.DB.Preload("Node").Where("id = ?", backupID).First(&backup).Error; err != nil {
		return c.Status(404).SendString("Backup não encontrado")
	}

	var settings models.SftpSettings
	if err := h.DB.First(&settings).Error; err != nil {
		return c.Status(400).SendString("SFTP não configurado")
	}
	if err := validateSFTPSettings(settings, true); err != nil {
		if c.Get("HX-Request") == "true" {
			setNotification(c, "O envio falhou: "+err.Error(), "error")
			return c.SendStatus(200)
		}
		return c.Status(400).SendString(err.Error())
	}

	if err := h.Sftp.Export(&backup, &settings); err != nil {
		if c.Get("HX-Request") == "true" {
			setNotification(c, fmt.Sprintf("O envio falhou: %v", err), "error")
			return c.SendStatus(200)
		}
		return c.Status(500).SendString(fmt.Sprintf("O envio falhou: %v", err))
	}

	backup.Exported = true
	if err := h.DB.Save(&backup).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).SendString("Backup enviado, mas a situação não foi salva")
	}
	writeAuditLog(h.DB, c, "success", "export", "Backup enviado", fmt.Sprintf("backup_id=%d node=%s", backup.ID, backup.Node.Name))

	if c.Get("HX-Request") == "true" {
		setNotification(c, "Backup enviado", "success")
		return c.SendStatus(200)
	}

	return c.SendString("Backup enviado")
}

func (h *FormHandler) PostSync(c *fiber.Ctx) error {
	var nodes []models.Node
	h.DB.Where("enabled = ?", true).Find(&nodes)

	var settings models.SftpSettings
	if err := h.DB.First(&settings).Error; err != nil {
		return c.Status(400).SendString("SFTP não configurado")
	}
	if err := validateSFTPSettings(settings, true); err != nil {
		setNotification(c, "O envio falhou: "+err.Error(), "error")
		return c.SendStatus(200)
	}

	successCount := 0
	failureCount := 0
	lastErr := ""
	for _, node := range nodes {
		var lastBackup models.NodeBackup
		err := h.DB.Where("node_id = ? AND status = ?", node.ID, "success").Order("created_at desc").First(&lastBackup).Error
		if err == nil {
			lastBackup.Node = node
			if err := h.Sftp.Export(&lastBackup, &settings); err == nil {
				lastBackup.Exported = true
				h.DB.Save(&lastBackup)
				successCount++
			} else {
				failureCount++
				lastErr = err.Error()
			}
		}
	}

	now := time.Now()
	settings.LastExportAt = &now
	if failureCount == 0 {
		settings.LastExportStatus = "success"
		settings.LastExportError = ""
	} else if successCount > 0 {
		settings.LastExportStatus = "partial"
		settings.LastExportError = lastErr
	} else {
		settings.LastExportStatus = "error"
		settings.LastExportError = lastErr
	}
	if err := h.Sftp.SaveStatus(&settings); err != nil {
		return c.Status(fiber.StatusInternalServerError).SendString("Envio concluído, mas a situação não foi salva")
	}
	writeAuditLog(h.DB, c, "success", "export", "Envio manual por SFTP concluído", fmt.Sprintf("exported=%d failed=%d", successCount, failureCount))

	if failureCount > 0 {
		setNotificationWithEvents(c, fmt.Sprintf("Envio parcial: %d enviados, %d com falha", successCount, failureCount), "warning", "exportSyncCompleted")
	} else {
		setNotificationWithEvents(c, fmt.Sprintf("Envio concluído: %d equipamentos", successCount), "success", "exportSyncCompleted")
	}
	return c.SendStatus(200)
}

// ── Alert Rule Forms ───────────────────────────────────

var supportedAlertProviders = map[string]bool{
	"webhook":  true,
	"telegram": true,
}

func (h *FormHandler) renderAlertRuleForm(c *fiber.Ctx, rule models.AlertRule, errMsg string, status int) error {
	if status != 0 {
		c.Status(status)
	}

	title := "Nova regra de alerta"
	if rule.ID != 0 {
		title = "Editar " + rule.Name
	}

	var groups []string
	h.DB.Model(&models.Node{}).
		Distinct(`"group"`).
		Where(`"group" <> ''`).
		Order(`"group" asc`).
		Pluck("group", &groups)

	return c.Render("alert_form", fiber.Map{
		"Title":        title,
		"Username":     c.Locals("username"),
		"Avatar":       c.Locals("avatar"),
		"Role":         c.Locals("role"),
		"CurrentRoute": "alerts",
		"ActiveTab":    "alerts",
		"Alert":        rule,
		"IsEdit":       rule.ID != 0,
		"Groups":       groups,
		"Error":        errMsg,
	}, "base")
}

func normalizeAlertTargetGroup(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || strings.EqualFold(value, "global") || value == "*" {
		return "*"
	}
	return value
}

func validateAlertURL(value string) error {
	if err := alert.ValidateWebhookURL(value); err != nil {
		return err
	}
	return nil
}

func validateAlertRule(rule models.AlertRule, hasWebhook bool, hasTelegramToken bool, hasTelegramChat bool) error {
	if strings.TrimSpace(rule.Name) == "" {
		return fmt.Errorf("informe o nome da regra")
	}
	if len(rule.Name) > 100 {
		return fmt.Errorf("o nome da regra pode ter até 100 caracteres")
	}
	if rule.TargetGroup == "" {
		return fmt.Errorf("informe o grupo de destino")
	}
	if !supportedAlertProviders[rule.Provider] {
		return fmt.Errorf("escolha um serviço de alerta válido")
	}
	if !rule.AlertOnDiff && !rule.AlertOnFailure && !rule.AlertOnDown {
		return fmt.Errorf("escolha pelo menos um evento")
	}
	if rule.Provider == "webhook" && !hasWebhook {
		return fmt.Errorf("informe a URL do webhook")
	}
	if rule.Provider == "telegram" && (!hasTelegramToken || !hasTelegramChat) {
		return fmt.Errorf("informe o token do bot e o ID do chat do Telegram")
	}
	return nil
}

func (h *FormHandler) NewAlertRule(c *fiber.Ctx) error {
	return h.renderAlertRuleForm(c, models.AlertRule{
		TargetGroup:    "*",
		Enabled:        true,
		Provider:       "webhook",
		AlertOnDiff:    true,
		AlertOnFailure: true,
		AlertOnDown:    true,
	}, "", 0)
}

func (h *FormHandler) EditAlertRule(c *fiber.Ctx) error {
	id := c.Params("id")
	var rule models.AlertRule
	if err := h.DB.Where("id = ?", id).First(&rule).Error; err != nil {
		return c.Status(404).SendString("Regra de alerta não encontrada")
	}

	return h.renderAlertRuleForm(c, rule, "", 0)
}

func (h *FormHandler) SaveAlertRule(c *fiber.Ctx) error {
	id := c.Params("id")
	var rule models.AlertRule

	if id != "" {
		if err := h.DB.Where("id = ?", id).First(&rule).Error; err != nil {
			return c.Status(404).SendString("Regra de alerta não encontrada")
		}
	}

	rule.Name = strings.TrimSpace(c.FormValue("name"))
	rule.TargetGroup = normalizeAlertTargetGroup(c.FormValue("target_group"))
	rule.Enabled = c.FormValue("enabled") == "on"
	rule.Provider = strings.TrimSpace(c.FormValue("provider"))
	if rule.Provider == "" {
		rule.Provider = "webhook"
	}
	rule.AlertOnDiff = c.FormValue("alert_on_diff") == "on"
	rule.AlertOnFailure = c.FormValue("alert_on_failure") == "on"
	rule.AlertOnDown = c.FormValue("alert_on_down") == "on"

	whURL := strings.TrimSpace(c.FormValue("webhook_url"))
	if whURL != "" {
		if err := validateAlertURL(whURL); err != nil {
			return h.renderAlertRuleForm(c, rule, err.Error()+".", fiber.StatusBadRequest)
		}
		enc, err := crypto.Encrypt(whURL)
		if err != nil {
			return h.renderAlertRuleForm(c, rule, "Erro ao criptografar a URL do webhook.", fiber.StatusInternalServerError)
		}
		rule.WebhookURL = enc
	}

	tToken := strings.TrimSpace(c.FormValue("telegram_token"))
	if tToken != "" {
		enc, err := crypto.Encrypt(tToken)
		if err != nil {
			return h.renderAlertRuleForm(c, rule, "Erro ao criptografar o token do Telegram.", fiber.StatusInternalServerError)
		}
		rule.TelegramToken = enc
	}

	tChatID := strings.TrimSpace(c.FormValue("telegram_chat_id"))
	if tChatID != "" {
		enc, err := crypto.Encrypt(tChatID)
		if err != nil {
			return h.renderAlertRuleForm(c, rule, "Erro ao criptografar o ID do chat.", fiber.StatusInternalServerError)
		}
		rule.TelegramChatID = enc
	}

	if err := validateAlertRule(rule, rule.WebhookURL != "", rule.TelegramToken != "", rule.TelegramChatID != ""); err != nil {
		return h.renderAlertRuleForm(c, rule, err.Error()+".", fiber.StatusBadRequest)
	}

	if err := h.DB.Save(&rule).Error; err != nil {
		log.Printf("[Alert] Failed to save alert rule: %v", err)
		return h.renderAlertRuleForm(c, rule, "Não foi possível salvar a regra.", fiber.StatusInternalServerError)
	}
	writeAuditLog(h.DB, c, "success", "alert", "Regra de alerta salva", "name="+rule.Name+" provider="+rule.Provider)

	setNotification(c, "Regra de alerta salva", "success")
	return c.Redirect("/settings/alerts")
}

func (h *FormHandler) DeleteAlertRule(c *fiber.Ctx) error {
	id := c.Params("id")
	var rule models.AlertRule
	if err := h.DB.Where("id = ?", id).First(&rule).Error; err != nil {
		if c.Get("HX-Request") == "true" {
			setNotification(c, "Regra de alerta não encontrada", "error")
			c.Set("HX-Reswap", "none")
			return c.SendString("")
		}
		return c.Status(404).SendString("Regra de alerta não encontrada")
	}

	if err := h.DB.Delete(&rule).Error; err != nil {
		if c.Get("HX-Request") == "true" {
			setNotification(c, "Não foi possível apagar a regra", "error")
			c.Set("HX-Reswap", "none")
			return c.SendString("")
		}
		return c.Status(500).SendString("Não foi possível apagar a regra")
	}
	writeAuditLog(h.DB, c, "warning", "alert", "Regra de alerta apagada", "name="+rule.Name)

	if c.Get("HX-Request") == "true" {
		setNotification(c, "Regra de alerta apagada", "success")
		return c.SendString("")
	}

	return c.Redirect("/settings/alerts")
}

func (h *FormHandler) TestAlertRule(c *fiber.Ctx) error {
	provider := strings.TrimSpace(c.FormValue("provider"))
	if provider == "" {
		provider = "webhook"
	}
	if !supportedAlertProviders[provider] {
		setNotification(c, "Escolha um serviço de alerta válido.", "error")
		return c.SendStatus(fiber.StatusBadRequest)
	}
	id := c.FormValue("id")
	msg := "Mensagem de teste do Mimic."

	if provider == "webhook" {
		whURL := strings.TrimSpace(c.FormValue("webhook_url"))
		if whURL == "" && id != "" && id != "0" {
			var rule models.AlertRule
			if h.DB.Where("id = ?", id).First(&rule).Error == nil && rule.WebhookURL != "" {
				decrypted, err := crypto.Decrypt(rule.WebhookURL)
				if err != nil {
					setNotification(c, "Não foi possível abrir a URL salva do webhook.", "error")
					return c.SendStatus(fiber.StatusInternalServerError)
				}
				whURL = decrypted
			}
		}
		if whURL == "" {
			setNotification(c, "Informe a URL do webhook.", "error")
			return c.SendStatus(fiber.StatusBadRequest)
		}
		if err := validateAlertURL(whURL); err != nil {
			setNotification(c, err.Error()+".", "error")
			return c.SendStatus(fiber.StatusBadRequest)
		}

		if err := alert.SendWebhook(whURL, msg); err != nil {
			setNotification(c, fmt.Sprintf("O teste do webhook falhou: %v", err), "error")
			return c.SendStatus(fiber.StatusBadGateway)
		}
	} else if provider == "telegram" {
		token := strings.TrimSpace(c.FormValue("telegram_token"))
		chatID := strings.TrimSpace(c.FormValue("telegram_chat_id"))

		if (token == "" || chatID == "") && id != "" && id != "0" {
			var rule models.AlertRule
			if h.DB.Where("id = ?", id).First(&rule).Error == nil {
				if token == "" && rule.TelegramToken != "" {
					decrypted, err := crypto.Decrypt(rule.TelegramToken)
					if err != nil {
						setNotification(c, "Não foi possível abrir o token salvo do Telegram.", "error")
						return c.SendStatus(fiber.StatusInternalServerError)
					}
					token = decrypted
				}
				if chatID == "" && rule.TelegramChatID != "" {
					decrypted, err := crypto.Decrypt(rule.TelegramChatID)
					if err != nil {
						setNotification(c, "Não foi possível abrir o ID do chat salvo.", "error")
						return c.SendStatus(fiber.StatusInternalServerError)
					}
					chatID = decrypted
				}
			}
		}

		if token == "" || chatID == "" {
			setNotification(c, "Informe o token e o ID do chat do Telegram.", "error")
			return c.SendStatus(fiber.StatusBadRequest)
		}

		if err := alert.SendTelegram(token, chatID, msg); err != nil {
			setNotification(c, fmt.Sprintf("O teste do Telegram falhou: %v", err), "error")
			return c.SendStatus(fiber.StatusBadGateway)
		}
	}

	setNotification(c, "Teste enviado. Confira o destino.", "success")
	return c.SendStatus(200)
}

func (h *FormHandler) SnoozeNode(c *fiber.Ctx) error {
	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil || id == 0 {
		return c.SendStatus(fiber.StatusBadRequest)
	}
	hours, _ := strconv.Atoi(c.Query("hours", "0"))

	var node models.Node
	if err := h.DB.Where("id = ?", id).First(&node).Error; err != nil {
		setNotification(c, "Equipamento não encontrado", "error")
		return c.SendStatus(404)
	}

	if hours > 0 {
		snoozeTime := time.Now().Add(time.Duration(hours) * time.Hour)
		node.AlertSnoozeUntil = &snoozeTime
		setNotification(c, fmt.Sprintf("Alertas silenciados por %d horas", hours), "success")
	} else {
		node.AlertSnoozeUntil = nil
		setNotification(c, "Alertas reativados", "success")
	}

	if err := h.DB.Model(&models.Node{}).Where("id = ?", node.ID).Update("alert_snooze_until", node.AlertSnoozeUntil).Error; err != nil {
		setNotification(c, "Não foi possível mudar os alertas", "error")
		return c.SendStatus(fiber.StatusInternalServerError)
	}
	writeAuditLog(h.DB, c, "info", "node", "Alertas do equipamento alterados", fmt.Sprintf("node=%s hours=%d", node.Name, hours))

	c.Set("HX-Redirect", "/nodes")
	return c.SendStatus(200)
}
