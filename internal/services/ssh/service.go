package ssh

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"mimic/internal/models"
	"mimic/internal/services/ssh/vendors"
	"mimic/pkg/crypto"
	"mimic/pkg/sshclient"

	"golang.org/x/crypto/ssh"
	"golang.org/x/text/encoding/charmap"
	"gorm.io/gorm"
)

const (
	defaultConnectBudget  = 2 * time.Minute
	defaultCommandTimeout = 90 * time.Second
	defaultPromptTimeout  = 3 * time.Second
	defaultPromptSettle   = 200 * time.Millisecond
	defaultMarkerGrace    = 2 * time.Second

	HostKeyMismatchMessage = "Atenção: a chave SSH do equipamento mudou. Pode ter sido trocado ou ser um ataque."
)

var (
	ErrHostKeyMismatch       = errors.New("host key mismatch")
	ErrCommandTimeout        = errors.New("command did not complete before deadline")
	ErrSessionClosedEarly    = errors.New("ssh session closed before output completed")
	ErrEmptyConfig           = errors.New("empty configuration output")
	ErrDeviceCommandRejected = errors.New("device rejected backup command")
)

type translatedError struct {
	sentinel error
	message  string
}

func (e *translatedError) Error() string { return e.message }
func (e *translatedError) Unwrap() error { return e.sentinel }

// IsHostKeyMismatchError reports whether a persisted error message represents
// an SSH host key mismatch failure.
func IsHostKeyMismatchError(message string) bool {
	return strings.Contains(message, HostKeyMismatchMessage) || strings.Contains(message, ErrHostKeyMismatch.Error())
}

type SSHService struct {
	DB             *gorm.DB
	ConnectBudget  time.Duration
	CommandTimeout time.Duration
	PromptTimeout  time.Duration
	PromptSettle   time.Duration
	MarkerGrace    time.Duration
}

func (s *SSHService) connectBudget() time.Duration {
	if s.ConnectBudget > 0 {
		return s.ConnectBudget
	}
	return defaultConnectBudget
}

func (s *SSHService) commandTimeout() time.Duration {
	if s.CommandTimeout > 0 {
		return s.CommandTimeout
	}
	return defaultCommandTimeout
}

func (s *SSHService) promptTimeout() time.Duration {
	if s.PromptTimeout > 0 {
		return s.PromptTimeout
	}
	return defaultPromptTimeout
}

func (s *SSHService) promptSettle() time.Duration {
	if s.PromptSettle > 0 {
		return s.PromptSettle
	}
	return defaultPromptSettle
}

func (s *SSHService) markerGrace() time.Duration {
	if s.MarkerGrace > 0 {
		return s.MarkerGrace
	}
	return defaultMarkerGrace
}

func (s *SSHService) Connect(node *models.Node) (*ssh.Client, error) {
	var authMethods []ssh.AuthMethod

	username := node.Username
	if node.SSHPrivateKey != "" {
		signer, err := ssh.ParsePrivateKey([]byte(node.SSHPrivateKey))
		if err != nil {
			return nil, fmt.Errorf("A chave privada guardada não é válida: %v", err)
		}
		authMethods = append(authMethods, ssh.PublicKeys(signer))
	} else {
		encPass := node.Password
		allowLegacyPlaintext := false
		// Priority: Credential (modern) > AccessAgent (legacy) > direct node credentials
		if node.CredentialID != nil && node.Credential != nil {
			encPass = node.Credential.Password
			if node.Credential.Username != "" {
				username = node.Credential.Username
			}
		} else if node.AccessAgentID != nil && node.AccessAgent != nil {
			encPass = node.AccessAgent.Password
			allowLegacyPlaintext = true
			if node.AccessAgent.Username != "" {
				username = node.AccessAgent.Username
			}
		}

		password, err := crypto.Decrypt(encPass)
		if err != nil {
			if !allowLegacyPlaintext {
				return nil, fmt.Errorf("O Mimic não conseguiu abrir a senha guardada. Salve a credencial de novo: %w", err)
			}
			// AccessAgent is a legacy model whose existing rows may still be plaintext.
			password = encPass
		}
		authMethods = append(authMethods, ssh.Password(password))
	}

	hostKeyCallback := func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		fingerprint := ssh.FingerprintSHA256(key)
		if node.SSHPublicFingerprint == "" {
			// TOFU: Trust on First Use
			if s.DB == nil || node.ID == 0 {
				return fmt.Errorf("SSH host fingerprint is not configured and cannot be persisted")
			}
			result := s.DB.Model(&models.Node{}).
				Where("id = ? AND (ssh_public_fingerprint IS NULL OR ssh_public_fingerprint = '')", node.ID).
				Update("ssh_public_fingerprint", fingerprint)
			if result.Error != nil {
				return fmt.Errorf("failed to persist SSH host fingerprint: %w", result.Error)
			}
			if result.RowsAffected == 0 {
				var persisted models.Node
				if err := s.DB.Select("ssh_public_fingerprint").First(&persisted, node.ID).Error; err != nil {
					return fmt.Errorf("failed to reload SSH host fingerprint: %w", err)
				}
				if persisted.SSHPublicFingerprint != fingerprint {
					return fmt.Errorf("%w: expected %s, got %s", ErrHostKeyMismatch, persisted.SSHPublicFingerprint, fingerprint)
				}
			}
			node.SSHPublicFingerprint = fingerprint
			return nil
		}

		if node.SSHPublicFingerprint != fingerprint {
			return fmt.Errorf("%w: expected %s, got %s", ErrHostKeyMismatch, node.SSHPublicFingerprint, fingerprint)
		}
		return nil
	}

	config := &ssh.ClientConfig{
		User:            username,
		Auth:            authMethods,
		HostKeyCallback: hostKeyCallback,
		Timeout:         30 * time.Second,
	}

	addr := net.JoinHostPort(node.IP, strconv.Itoa(node.Port))
	client, err := sshclient.Dial(addr, config, s.connectBudget())
	if err != nil {
		return nil, translateSSHError(fmt.Errorf("não conectou: %w", err))
	}

	return client, nil
}

func (s *SSHService) RunInteractiveCommand(client *ssh.Client, prepCommands []string, mainCommand string) (string, error) {
	return s.runInteractiveCommand(client, prepCommands, mainCommand, nil)
}

func (s *SSHService) runInteractiveCommand(client *ssh.Client, prepCommands []string, mainCommand string, endMarkers []string) (string, error) {
	session, err := client.NewSession()
	if err != nil {
		return "", fmt.Errorf("failed to create session: %w", err)
	}
	defer session.Close()

	// Request PTY to emulate a real terminal
	modes := ssh.TerminalModes{
		ssh.ECHO:          0,     // Disable echoing
		ssh.TTY_OP_ISPEED: 14400, // input speed = 14.4kbaud
		ssh.TTY_OP_OSPEED: 14400, // output speed = 14.4kbaud
	}
	if err := session.RequestPty("vt100", 80, 24, modes); err != nil {
		return "", fmt.Errorf("request for pseudo terminal failed: %w", err)
	}

	stdin, err := session.StdinPipe()
	if err != nil {
		return "", err
	}

	stdout, err := session.StdoutPipe()
	if err != nil {
		return "", err
	}

	if err := session.Shell(); err != nil {
		return "", fmt.Errorf("failed to start shell: %w", err)
	}

	var output limitedBuffer
	var outputErr error
	var outputMu sync.Mutex
	dataReady := make(chan struct{}, 1)
	done := make(chan struct{})

	go func() {
		buf := make([]byte, 4096)
		for {
			n, readErr := stdout.Read(buf)
			if n > 0 {
				outputMu.Lock()
				_, writeErr := output.Write(buf[:n])
				if writeErr != nil && outputErr == nil {
					outputErr = writeErr
				}
				outputMu.Unlock()
				select {
				case dataReady <- struct{}{}:
				default:
				}
				if writeErr != nil {
					break
				}
			}
			if readErr != nil {
				outputMu.Lock()
				if readErr != io.EOF && outputErr == nil {
					outputErr = readErr
				}
				outputMu.Unlock()
				break
			}
		}
		close(done)
	}()

	snapshot := func() (string, error) {
		outputMu.Lock()
		defer outputMu.Unlock()
		return output.String(), outputErr
	}

	overallDeadline := time.Now().Add(s.commandTimeout())
	promptTimeout := s.promptTimeout()
	promptSettle := s.promptSettle()
	markerGrace := s.markerGrace()

	waitForPrompt := func(startOffset int, expectedPrompt string) (string, error) {
		limit := time.Now().Add(promptTimeout)
		if limit.After(overallDeadline) {
			limit = overallDeadline
		}
		maxWait := time.Until(limit)
		if maxWait <= 0 {
			return expectedPrompt, translateSSHError(ErrCommandTimeout)
		}

		maxTimer := time.NewTimer(maxWait)
		defer maxTimer.Stop()

		var settleTimer *time.Timer
		var settleC <-chan time.Time
		stopSettle := func() {
			if settleTimer != nil {
				if !settleTimer.Stop() {
					select {
					case <-settleTimer.C:
					default:
					}
				}
				settleC = nil
			}
		}
		defer stopSettle()

		lastSeenLen := startOffset
		detected := ""

		for {
			cur, readErr := snapshot()
			if readErr != nil {
				return "", readErr
			}
			if len(cur) > startOffset {
				segment := cur[startOffset:]
				candidate := extractPrompt(segment)
				if candidate != "" {
					detected = candidate
					if len(cur) != lastSeenLen || settleC == nil {
						lastSeenLen = len(cur)
						stopSettle()
						if settleTimer == nil {
							settleTimer = time.NewTimer(promptSettle)
						} else {
							settleTimer.Reset(promptSettle)
						}
						settleC = settleTimer.C
					}
				} else {
					lastSeenLen = len(cur)
					stopSettle()
				}
			}

			select {
			case <-dataReady:
			case <-settleC:
				cur, readErr := snapshot()
				if readErr != nil {
					return "", readErr
				}
				if len(cur) == lastSeenLen && detected != "" {
					return detected, nil
				}
			case <-done:
				_, readErr := snapshot()
				if readErr != nil {
					return "", readErr
				}
				return "", translateSSHError(ErrSessionClosedEarly)
			case <-maxTimer.C:
				cur, readErr := snapshot()
				if readErr != nil {
					return "", readErr
				}
				if time.Now().After(overallDeadline) {
					return "", translateSSHError(ErrCommandTimeout)
				}
				if len(cur) > startOffset {
					if candidate := extractPrompt(cur[startOffset:]); candidate != "" {
						return candidate, nil
					}
				}
				return expectedPrompt, nil
			}
		}
	}

	// Learn the device prompt before sending the main command.
	learnedPrompt, err := waitForPrompt(0, "")
	if err != nil {
		return "", err
	}

	// Send preparation commands and wait for the prompt after each one.
	for _, cmd := range prepCommands {
		cur, readErr := snapshot()
		if readErr != nil {
			return "", readErr
		}
		beforePrep := len(cur)
		if _, err := fmt.Fprintf(stdin, "%s\n", cmd); err != nil {
			return "", err
		}
		nextPrompt, err := waitForPrompt(beforePrep, learnedPrompt)
		if err != nil {
			return "", err
		}
		if nextPrompt != "" {
			learnedPrompt = nextPrompt
		}
	}

	curBeforeMain, readErr := snapshot()
	if readErr != nil {
		return "", readErr
	}
	mainStart := len(curBeforeMain)

	// Send main command.
	if _, err := fmt.Fprintf(stdin, "%s\n", mainCommand); err != nil {
		return "", err
	}

	remaining := time.Until(overallDeadline)
	if remaining <= 0 {
		return "", translateSSHError(ErrCommandTimeout)
	}
	deadlineTimer := time.NewTimer(remaining)
	defer deadlineTimer.Stop()

	var graceTimer *time.Timer
	var graceC <-chan time.Time
	graceLen := -1
	stopGrace := func() {
		if graceTimer != nil {
			if !graceTimer.Stop() {
				select {
				case <-graceTimer.C:
				default:
				}
			}
			graceC = nil
		}
		graceLen = -1
	}
	defer stopGrace()

	for {
		cur, readErr := snapshot()
		if readErr != nil {
			return "", readErr
		}
		afterMain := cur[mainStart:]
		openBanner := inOpenBanner(afterMain)

		if !openBanner && learnedPrompt != "" && promptAtCursor(afterMain, learnedPrompt, mainCommand) {
			return trimInteractiveOutput(afterMain, learnedPrompt, mainCommand), nil
		}

		graceCandidate := !openBanner && (hasEndMarker(afterMain, endMarkers, mainCommand, false) ||
			(learnedPrompt != "" && promptFollowedByNewline(afterMain, learnedPrompt, mainCommand)))
		if graceCandidate {
			if len(afterMain) != graceLen || graceC == nil {
				stopGrace()
				graceLen = len(afterMain)
				if graceTimer == nil {
					graceTimer = time.NewTimer(markerGrace)
				} else {
					graceTimer.Reset(markerGrace)
				}
				graceC = graceTimer.C
			}
		} else {
			stopGrace()
		}

		select {
		case <-dataReady:
		case <-graceC:
			cur, readErr := snapshot()
			if readErr != nil {
				return "", readErr
			}
			afterMain = cur[mainStart:]
			if len(afterMain) == graceLen && !inOpenBanner(afterMain) &&
				(hasEndMarker(afterMain, endMarkers, mainCommand, false) ||
					(learnedPrompt != "" && promptFollowedByNewline(afterMain, learnedPrompt, mainCommand))) {
				return trimInteractiveOutput(afterMain, learnedPrompt, mainCommand), nil
			}
		case <-done:
			cur, readErr := snapshot()
			if readErr != nil {
				return "", readErr
			}
			afterMain = cur[mainStart:]
			if !inOpenBanner(afterMain) &&
				((learnedPrompt != "" && (promptAtCursor(afterMain, learnedPrompt, mainCommand) || promptFollowedByNewline(afterMain, learnedPrompt, mainCommand))) ||
					hasEndMarker(afterMain, endMarkers, mainCommand, true)) {
				return trimInteractiveOutput(afterMain, learnedPrompt, mainCommand), nil
			}
			return "", translateSSHError(ErrSessionClosedEarly)
		case <-deadlineTimer.C:
			_, readErr := snapshot()
			if readErr != nil {
				return "", readErr
			}
			return "", translateSSHError(ErrCommandTimeout)
		}
	}
}

func (s *SSHService) PerformBackup(node *models.Node) (string, error) {
	client, err := s.Connect(node)
	if err != nil {
		return "", err
	}
	defer client.Close()

	driver, err := vendors.GetDriver(node.Vendor)
	if err != nil {
		return "", err
	}

	var raw string
	if driver.RequiresPTY() {
		var endMarkers []string
		if provider, ok := driver.(vendors.EndMarkerProvider); ok {
			endMarkers = provider.EndMarkers()
		}
		raw, err = s.runInteractiveCommand(client, driver.GetPrepCommands(), driver.GetBackupCommand(), endMarkers)
	} else {
		raw, err = s.runExecCommand(client, driver.GetPrepCommands(), driver.GetBackupCommand(), driver)
	}
	if err != nil {
		return "", translateSSHError(err)
	}

	raw = validText(raw)
	normalized := driver.NormalizeConfig(raw)
	if strings.TrimSpace(normalized) == "" {
		return "", translateSSHError(ErrEmptyConfig)
	}
	if detector, ok := driver.(vendors.ErrorOutputDetector); ok && detector.IsErrorOutput(normalized) {
		return "", translateSSHError(ErrDeviceCommandRejected)
	}

	if reader, ok := driver.(vendors.FactsReader); ok {
		if f := reader.ReadFacts(raw); f != (vendors.Facts{}) {
			node.DeviceModel, node.OSVersion, node.Serial = f.Model, f.OSVersion, f.Serial
		}
	}
	return normalized, nil
}

// validText makes the output safe for PostgreSQL, which only takes UTF-8 without NUL.
// Older devices send accents in Windows-1252, sometimes in a few lines only.
func validText(raw string) string {
	raw = strings.ReplaceAll(raw, "\x00", "")
	if utf8.ValidString(raw) {
		return raw
	}
	lines := strings.SplitAfter(raw, "\n")
	for i, line := range lines {
		if utf8.ValidString(line) {
			continue
		}
		decoded, err := charmap.Windows1252.NewDecoder().String(line)
		if err != nil {
			decoded = strings.ToValidUTF8(line, "\uFFFD")
		}
		lines[i] = decoded
	}
	return strings.Join(lines, "")
}

func (s *SSHService) RunExecCommand(client *ssh.Client, prepCommands []string, mainCommand string) (string, error) {
	return s.runExecCommand(client, prepCommands, mainCommand, nil)
}

func (s *SSHService) runExecCommand(client *ssh.Client, prepCommands []string, mainCommand string, driver vendors.Driver) (string, error) {
	cmdStr := mainCommand
	if len(prepCommands) > 0 {
		cmdStr = strings.Join(prepCommands, "; ") + "; " + mainCommand
	}

	session, err := client.NewSession()
	if err != nil {
		return "", fmt.Errorf("failed to create session: %w", err)
	}
	defer session.Close()

	var output limitedBuffer
	session.Stdout = &output
	session.Stderr = &output
	runErr := session.Run(cmdStr)
	result := output.String()
	if runErr != nil {
		if driver != nil {
			if detector, ok := driver.(vendors.ErrorOutputDetector); ok {
				if detector.IsErrorOutput(driver.NormalizeConfig(result)) {
					return "", translateSSHError(ErrDeviceCommandRejected)
				}
			}
		}
		return "", runErr
	}
	if strings.TrimSpace(result) == "" {
		return "", translateSSHError(ErrEmptyConfig)
	}
	return result, nil
}

func translateSSHError(err error) error {
	if err == nil {
		return nil
	}
	var te *translatedError
	if errors.As(err, &te) {
		return te
	}
	if errors.Is(err, ErrHostKeyMismatch) || strings.Contains(err.Error(), ErrHostKeyMismatch.Error()) {
		return &translatedError{sentinel: ErrHostKeyMismatch, message: HostKeyMismatchMessage}
	}
	if errors.Is(err, ErrCommandTimeout) {
		return &translatedError{sentinel: ErrCommandTimeout, message: "O equipamento não concluiu o envio da configuração a tempo."}
	}
	if errors.Is(err, ErrSessionClosedEarly) {
		return &translatedError{sentinel: ErrSessionClosedEarly, message: "A conexão SSH foi encerrada antes do fim da configuração."}
	}
	if errors.Is(err, ErrEmptyConfig) {
		return &translatedError{sentinel: ErrEmptyConfig, message: "O equipamento retornou uma configuração vazia."}
	}
	if errors.Is(err, ErrDeviceCommandRejected) {
		return &translatedError{sentinel: ErrDeviceCommandRejected, message: "O equipamento recusou o comando de backup. Confira se o usuário tem permissão para ler a configuração e se a marca escolhida está correta."}
	}

	errStr := err.Error()

	if strings.Contains(errStr, "no common algorithm") {
		return fmt.Errorf("O equipamento só oferece algoritmos de SSH antigos, que o Mimic não aceita. Atualize o sistema dele ou habilite algoritmos atuais.")
	}
	if strings.Contains(errStr, "unable to authenticate") {
		return fmt.Errorf("Usuário ou senha incorretos neste equipamento.")
	}
	if strings.Contains(errStr, "connection refused") {
		return fmt.Errorf("Conexão recusada: a porta SSH pode estar fechada no equipamento.")
	}
	if strings.Contains(errStr, "i/o timeout") || strings.Contains(errStr, "timed out") {
		return fmt.Errorf("O equipamento não respondeu a tempo. Pode estar fora do ar.")
	}
	if strings.Contains(errStr, "handshake failed") {
		return fmt.Errorf("O equipamento encerrou a conexão SSH antes do login. Confira a porta, o limite de sessões e os IPs que ele aceita.")
	}
	if strings.Contains(errStr, "no route to host") {
		return fmt.Errorf("Sem rota: o IP está errado ou não é alcançado.")
	}
	if strings.Contains(errStr, "network is unreachable") {
		return fmt.Errorf("Rede inacessível: não há rota até o equipamento.")
	}

	return err
}

// ── Interactive prompt & completion helpers ────────────

var ansiCSIRe = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

func stripANSI(s string) string {
	if !strings.ContainsRune(s, '\x1b') {
		return s
	}
	return ansiCSIRe.ReplaceAllString(s, "")
}

func cleanLine(line string) string {
	line = strings.TrimRight(line, "\r")
	if idx := strings.LastIndexByte(line, '\r'); idx >= 0 {
		line = line[idx+1:]
	}
	return strings.TrimSpace(stripANSI(line))
}

func lastLineFragment(s string) string {
	if idx := strings.LastIndexByte(s, '\n'); idx >= 0 {
		s = s[idx+1:]
	}
	return cleanLine(s)
}

func hasAlphaNum(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

func isLikelyPrompt(line string) bool {
	line = strings.TrimSpace(stripANSI(line))
	if len(line) < 2 || len(line) > 80 {
		return false
	}
	if strings.Count(line, " ") > 1 {
		return false
	}
	last := line[len(line)-1]
	switch last {
	case '#', '>', '$', '%':
		// Require at least one letter or digit before the prompt terminator so
		// bare "#" or "###" separator lines are never learned as prompts.
		return hasAlphaNum(line[:len(line)-1])
	case ']':
		return strings.HasPrefix(line, "[") && hasAlphaNum(line[1:len(line)-1])
	default:
		return false
	}
}

func extractPrompt(segment string) string {
	if tail := lastLineFragment(segment); tail != "" {
		if isLikelyPrompt(tail) {
			return tail
		}
		return ""
	}
	// If the segment ended with a newline, check the last non-empty line.
	lines := strings.Split(segment, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := cleanLine(lines[i])
		if line == "" {
			continue
		}
		if isLikelyPrompt(line) {
			return line
		}
		return ""
	}
	return ""
}

func isEchoOrPromptLine(trimmed, learnedPrompt, mainCommand string) bool {
	if trimmed == "" {
		return true
	}
	if mainCommand != "" {
		if trimmed == mainCommand {
			return true
		}
		if learnedPrompt != "" && (trimmed == learnedPrompt+mainCommand || trimmed == learnedPrompt+" "+mainCommand) {
			return true
		}
	}
	if learnedPrompt != "" && trimmed == learnedPrompt {
		return true
	}
	return false
}

func hasCommandOutput(body, learnedPrompt, mainCommand string) bool {
	lines := strings.Split(body, "\n")
	for _, line := range lines {
		trimmed := cleanLine(line)
		if isEchoOrPromptLine(trimmed, learnedPrompt, mainCommand) {
			continue
		}
		return true
	}
	return false
}

// promptAtCursor matches when the learned prompt sits at the trailing cursor
// position after at least one line of real command output.
func promptAtCursor(afterMain, learnedPrompt, mainCommand string) bool {
	lastNL := strings.LastIndexByte(afterMain, '\n')
	if lastNL < 0 {
		return false
	}
	tail := lastLineFragment(afterMain[lastNL+1:])
	if tail != learnedPrompt {
		return false
	}
	return hasCommandOutput(afterMain[:lastNL], learnedPrompt, mainCommand)
}

// promptFollowedByNewline matches devices that emit a newline after the final
// prompt. Callers wait a grace period (or EOF) before accepting this so a line
// matching the prompt mid-stream does not cut off remaining output.
func promptFollowedByNewline(afterMain, learnedPrompt, mainCommand string) bool {
	if lastLineFragment(afterMain) != "" {
		return false
	}
	lines := strings.Split(afterMain, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		trimmed := cleanLine(lines[i])
		if trimmed == "" {
			continue
		}
		if trimmed != learnedPrompt {
			return false
		}
		body := strings.Join(lines[:i], "\n")
		return hasCommandOutput(body, learnedPrompt, mainCommand)
	}
	return false
}

// hasEndMarker checks whether the final non-empty line in afterMain is an exact
// column-0 vendor end marker (e.g. "end" on Cisco IOS or "return" on Huawei).
// Unless eof is true, the marker line must already be terminated by a newline
// so partial reads like "end" + "-of-file" never trigger prematurely.
func hasEndMarker(afterMain string, endMarkers []string, mainCommand string, eof bool) bool {
	if len(endMarkers) == 0 {
		return false
	}
	if !eof && !strings.HasSuffix(afterMain, "\n") {
		return false
	}
	lines := strings.Split(afterMain, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		raw := strings.TrimRight(stripANSI(lines[i]), "\r")
		if strings.TrimSpace(raw) == "" {
			continue
		}
		// Keep leading whitespace intact so indented nested lines (" end") do
		// not match a column-0 vendor end marker.
		candidate := strings.TrimRight(raw, " \t")
		matched := false
		for _, marker := range endMarkers {
			if candidate == marker {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
		body := strings.Join(lines[:i], "\n")
		return hasCommandOutput(body, "", mainCommand)
	}
	return false
}

// inOpenBanner tracks Cisco "banner <type> <delim>" and Huawei
// "header <login|shell> information <delim>" blocks so marker words or prompt
// strings inside a banner do not cause premature completion.
func inOpenBanner(text string) bool {
	var delim string
	lines := strings.Split(text, "\n")
	for _, raw := range lines {
		line := strings.TrimRight(stripANSI(raw), "\r")
		if delim != "" {
			if bannerLineContainsDelim(line, delim) {
				delim = ""
			}
			continue
		}
		if nextDelim, rest, ok := parseBannerStart(line); ok {
			if !bannerLineContainsDelim(rest, nextDelim) {
				delim = nextDelim
			}
		}
	}
	return delim != ""
}

func bannerLineContainsDelim(line, delim string) bool {
	if strings.Contains(line, delim) {
		return true
	}
	if delim == "^C" && strings.ContainsRune(line, '\x03') {
		return true
	}
	return false
}

func parseBannerStart(line string) (delim string, rest string, ok bool) {
	trimmed := strings.TrimLeft(line, " \t")
	lower := strings.ToLower(trimmed)

	// Cisco: "banner <type> <delim>[text]"
	if strings.HasPrefix(lower, "banner ") {
		afterBanner := strings.TrimLeft(trimmed[len("banner "):], " \t")
		sp := strings.IndexAny(afterBanner, " \t")
		if sp <= 0 {
			return "", "", false
		}
		afterType := strings.TrimLeft(afterBanner[sp+1:], " \t")
		if afterType == "" {
			return "", "", false
		}
		if strings.HasPrefix(afterType, "^C") {
			return "^C", afterType[2:], true
		}
		_, size := utf8.DecodeRuneInString(afterType)
		return afterType[:size], afterType[size:], true
	}

	// Huawei: "header <login|shell> information <delim>[text]"
	if strings.HasPrefix(lower, "header ") {
		const marker = " information "
		idx := strings.Index(lower, marker)
		if idx <= 0 {
			return "", "", false
		}
		afterInfo := strings.TrimLeft(trimmed[idx+len(marker):], " \t")
		if afterInfo == "" {
			return "", "", false
		}
		_, size := utf8.DecodeRuneInString(afterInfo)
		return afterInfo[:size], afterInfo[size:], true
	}

	return "", "", false
}

// trimInteractiveOutput removes the leading echoed main command (and any stray
// prompt before it) and the trailing learned prompt from afterMain, preserving
// original line endings inside the command output.
func trimInteractiveOutput(afterMain, learnedPrompt, mainCommand string) string {
	out := afterMain

	// Strip leading blank lines, stray prompts, and the first echoed mainCommand line.
	for len(out) > 0 {
		nl := strings.IndexByte(out, '\n')
		var firstLine, rest string
		if nl >= 0 {
			firstLine = out[:nl]
			rest = out[nl+1:]
		} else {
			firstLine = out
			rest = ""
		}
		trimmed := cleanLine(firstLine)
		if trimmed == "" || (learnedPrompt != "" && trimmed == learnedPrompt) {
			out = rest
			continue
		}
		if mainCommand != "" && (trimmed == mainCommand ||
			(learnedPrompt != "" && (trimmed == learnedPrompt+mainCommand || trimmed == learnedPrompt+" "+mainCommand))) {
			out = rest
			break
		}
		// ECHO=0 case: learnedPrompt glued directly onto the first output line.
		if learnedPrompt != "" && strings.HasPrefix(out, learnedPrompt) {
			out = out[len(learnedPrompt):]
		}
		break
	}

	// Strip trailing learnedPrompt (at cursor or followed by trailing blank lines).
	if learnedPrompt != "" {
		for {
			lastNL := strings.LastIndexByte(out, '\n')
			if lastNL < 0 {
				if cleanLine(out) == learnedPrompt {
					out = ""
				}
				break
			}
			tail := out[lastNL+1:]
			trimmedTail := cleanLine(tail)
			if trimmedTail == "" {
				// Look one line up in case the prompt was followed by a newline.
				prev := strings.TrimRight(out[:lastNL], "\r")
				prevNL := strings.LastIndexByte(prev, '\n')
				var prevLine string
				if prevNL >= 0 {
					prevLine = prev[prevNL+1:]
				} else {
					prevLine = prev
				}
				if cleanLine(prevLine) == learnedPrompt {
					if prevNL >= 0 {
						out = prev[:prevNL+1]
					} else {
						out = ""
					}
					break
				}
				break
			}
			if trimmedTail == learnedPrompt {
				out = out[:lastNL+1]
			}
			break
		}
	}

	return out
}

// limitedBuffer bounds remote stdout/stderr, shared by both SSH collection modes.
const maxConfigBytes = 4 * 1024 * 1024

type limitedBuffer struct {
	buffer bytes.Buffer
	mu     sync.Mutex
	lines  int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	lines := bytes.Count(p, []byte{'\n'})
	if b.lines+lines >= 20000 {
		return 0, fmt.Errorf("a configuração passou do limite de linhas")
	}
	if len(p) > maxConfigBytes-b.buffer.Len() {
		return 0, fmt.Errorf("a configuração passou de %d bytes", maxConfigBytes)
	}
	b.lines += lines
	return b.buffer.Write(p)
}

func (b *limitedBuffer) String() string { b.mu.Lock(); defer b.mu.Unlock(); return b.buffer.String() }
func (b *limitedBuffer) Len() int       { b.mu.Lock(); defer b.mu.Unlock(); return b.buffer.Len() }
