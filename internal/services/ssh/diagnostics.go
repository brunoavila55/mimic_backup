package ssh

import (
	"context"
	"errors"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"mimic/internal/models"
	"mimic/internal/services/ssh/vendors"
)

// DiagnosticResult is the answer to one query, or why there is none.
type DiagnosticResult struct{ Kind, Text, Error string }

// ErrDiagnostics carries a message that is safe to show.
type ErrDiagnostics string

func (e ErrDiagnostics) Error() string { return string(e) }

// visitNode loads what is needed to enter a device on request.
func (s *SSHService) visitNode(ctx context.Context, nodeID int64) (*models.Node, vendors.Driver, error) {
	var node models.Node
	if err := s.DB.WithContext(ctx).Preload("Credential").Preload("AccessAgent").First(&node, nodeID).Error; err != nil {
		return nil, nil, err
	}
	if !node.Enabled {
		return nil, nil, ErrDiagnostics("A coleta por SSH deste equipamento está desligada.")
	}
	driver, err := vendors.GetDriver(node.Vendor)
	if err != nil {
		return nil, nil, errOnlyMikroTik
	}
	return &node, driver, nil
}

const errOnlyMikroTik = ErrDiagnostics("Por enquanto, só MikroTik aceita consultas.")

// connectQuickly gives up before a backup would: a person and an AI app are waiting.
func (s *SSHService) connectQuickly(node *models.Node) (*ssh.Client, error) {
	quick := *s
	quick.ConnectBudget = 45 * time.Second
	client, err := quick.Connect(node)
	if err != nil {
		return nil, ErrDiagnostics(err.Error())
	}
	return client, nil
}

// Diagnose enters the device once and runs queries of the driver's fixed list. The raw text
// may have secrets: whoever receives it must mask it. One refused query does not stop the others.
func (s *SSHService) Diagnose(ctx context.Context, nodeID int64, kinds []string, address, iface string) ([]DiagnosticResult, error) {
	node, driver, err := s.visitNode(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	provider, ok := driver.(vendors.DiagnosticsProvider)
	if !ok {
		return nil, errOnlyMikroTik
	}
	target, err := vendors.ParseTarget(address, iface)
	if err != nil {
		return nil, ErrDiagnostics(err.Error())
	}
	commands := make([][]string, len(kinds))
	for i, kind := range kinds {
		if commands[i], err = provider.Diagnostic(kind, target); err != nil {
			return nil, ErrDiagnostics(kind + ": " + err.Error())
		}
	}
	client, err := s.connectQuickly(node)
	if err != nil {
		return nil, err
	}
	defer client.Close()
	defer context.AfterFunc(ctx, func() { client.Close() })()

	results := make([]DiagnosticResult, len(kinds))
	for i, kind := range kinds {
		results[i].Kind = kind
		for _, command := range commands[i] {
			text, err := s.runExecCommand(client, nil, command, driver)
			if errors.Is(err, ErrEmptyConfig) {
				text, err = "", nil // no neighbor or no route is also an answer
			}
			if detector, ok := driver.(vendors.ErrorOutputDetector); ok && err == nil && strings.TrimSpace(text) != "" && detector.IsErrorOutput(text) {
				err = ErrDeviceCommandRejected
			}
			if err == nil {
				results[i].Text, results[i].Error = validText(text), ""
				break
			}
			results[i].Error = "O equipamento não respondeu a esta consulta. Pode faltar permissão ao usuário (ping precisa de test) ou o recurso não existir nele."
		}
	}
	return results, ctx.Err()
}
