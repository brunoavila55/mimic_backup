package ssh

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"mimic/internal/services/ssh/vendors"
)

const (
	queryTimeout  = 30 * time.Second
	maxQueryBytes = 128 << 10 // the AI app receives less than this
)

// QueryResult is the answer to one command. Partial tells that it was cut by size or by time.
type QueryResult struct {
	Command, Text, Error string
	Partial              bool
}

// CheckQueries refuses the commands that could change a device, without entering it. It returns
// them as they will run.
func (s *SSHService) CheckQueries(ctx context.Context, nodeID int64, commands []string) ([]string, error) {
	_, driver, err := s.visitNode(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	provider, ok := driver.(vendors.QueryProvider)
	if !ok {
		return nil, errOnlyMikroTik
	}
	return checkQueries(provider, commands)
}

func checkQueries(provider vendors.QueryProvider, commands []string) ([]string, error) {
	safe := make([]string, len(commands))
	for i, command := range commands {
		var err error
		if safe[i], err = provider.CheckQuery(command); err != nil {
			return nil, ErrDiagnostics("Comando recusado: " + err.Error())
		}
	}
	return safe, nil
}

// Query enters the device once, confirms that the user only reads and runs the commands. Each one
// is checked here again, so no caller can skip it. Without commands, it only confirms the user.
// The raw text may have secrets: whoever receives it must mask it.
func (s *SSHService) Query(ctx context.Context, nodeID int64, commands []string) ([]QueryResult, error) {
	node, driver, err := s.visitNode(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	provider, ok := driver.(vendors.QueryProvider)
	if !ok {
		return nil, errOnlyMikroTik
	}
	safe, err := checkQueries(provider, commands)
	if err != nil {
		return nil, err
	}
	client, err := s.connectQuickly(node)
	if err != nil {
		return nil, err
	}
	defer client.Close()
	defer context.AfterFunc(ctx, func() { client.Close() })()

	err = provider.CheckReadOnly(client.User(), func(command string) (string, error) {
		r := runQuery(client, command)
		if r.Error != "" || r.Partial {
			return "", ErrDiagnostics("O Mimic não conseguiu ler as permissões do usuário deste equipamento, então não fez a consulta.")
		}
		return r.Text, nil
	})
	if err != nil {
		return nil, ErrDiagnostics(err.Error())
	}
	detector, _ := driver.(vendors.ErrorOutputDetector)
	results := make([]QueryResult, len(safe))
	for i, command := range safe {
		r := runQuery(client, command)
		if r.Error == "" && strings.TrimSpace(r.Text) != "" && detector != nil && detector.IsErrorOutput(r.Text) {
			// The device says which word it did not know, and that is not a secret.
			r.Text, r.Error = "", "O equipamento recusou: "+firstLine(r.Text)
		}
		results[i] = r
	}
	return results, ctx.Err()
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	if r := []rune(line); len(r) > 200 {
		line = string(r[:200])
	}
	return strings.TrimSpace(line)
}

// boundedBuffer keeps the start of the answer and reports when it is full.
type boundedBuffer struct {
	mu   sync.Mutex
	text []byte
	full chan struct{}
}

var errFull = errors.New("answer too long")

func (b *boundedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	room := maxQueryBytes - len(b.text)
	if len(p) <= room {
		b.text = append(b.text, p...)
		return len(p), nil
	}
	if room >= 0 {
		b.text = append(b.text, p[:room]...)
		select {
		case <-b.full:
		default:
			close(b.full)
		}
	}
	return room, errFull
}

// runQuery stops reading when the answer is too long or takes too long, and keeps what came.
func runQuery(client *ssh.Client, command string) QueryResult {
	r := QueryResult{Command: command}
	const failed = "O equipamento não respondeu a este comando."
	session, err := client.NewSession()
	if err != nil {
		r.Error = failed
		return r
	}
	defer session.Close()
	out := &boundedBuffer{full: make(chan struct{})}
	session.Stdout, session.Stderr = out, out
	if err := session.Start(command); err != nil {
		r.Error = failed
		return r
	}
	done := make(chan error, 1)
	go func() { done <- session.Wait() }()
	timer := time.NewTimer(queryTimeout)
	defer timer.Stop()
	select {
	case err = <-done:
	case <-out.full:
		r.Partial, err = true, nil
	case <-timer.C:
		r.Partial, err = true, nil
	}
	select { // both may be ready
	case <-out.full:
		r.Partial, err = true, nil
	default:
	}
	var status *ssh.ExitError
	if err != nil && !errors.As(err, &status) { // the connection ended first
		r.Partial = true
	}
	out.mu.Lock()
	text := string(out.text)
	out.mu.Unlock()
	if r.Partial { // the last line may have half of a password, without the word that gives it away
		text = text[:strings.LastIndexByte(text, '\n')+1]
	}
	r.Text = validText(text)
	// RouterOS 7 also ends with an error status when it explains the error in the text.
	if err != nil && strings.TrimSpace(r.Text) == "" {
		r.Error = failed
	}
	return r
}
