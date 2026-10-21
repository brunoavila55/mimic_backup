// Package sshclient bounds the complete lifetime of an SSH connection, including
// negotiation, channels and SFTP operations, rather than only TCP establishment.
package sshclient

import (
	"fmt"
	"net"
	"time"

	"golang.org/x/crypto/ssh"
)

func Dial(addr string, config *ssh.ClientConfig, budget time.Duration) (*ssh.Client, error) {
	deadline := time.Now().Add(budget)
	dialBudget := budget
	if config.Timeout > 0 && config.Timeout < dialBudget {
		dialBudget = config.Timeout
	}
	raw, err := net.DialTimeout("tcp", addr, dialBudget)
	if err != nil {
		return nil, err
	}
	if err := raw.SetDeadline(deadline); err != nil {
		raw.Close()
		return nil, err
	}
	conn, channels, requests, err := ssh.NewClientConn(raw, addr, config)
	if err != nil {
		raw.Close()
		return nil, fmt.Errorf("SSH negotiation failed: %w", err)
	}
	return ssh.NewClient(conn, channels, requests), nil
}
