package sshclient

import (
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"net"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

func endpoint(t *testing.T, mode string) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := ssh.NewSignerFromKey(key)
	config := &ssh.ServerConfig{NoClientAuth: true}
	config.AddHostKey(signer)
	go func() {
		raw, err := listener.Accept()
		if err != nil {
			return
		}
		defer raw.Close()
		if mode == "handshake" {
			io.Copy(io.Discard, raw)
			return
		}
		conn, channels, requests, err := ssh.NewServerConn(raw, config)
		if err != nil {
			return
		}
		defer conn.Close()
		go ssh.DiscardRequests(requests)
		for incoming := range channels {
			channel, requests, err := incoming.Accept()
			if err != nil {
				return
			}
			go func() {
				defer channel.Close()
				for request := range requests {
					request.Reply(true, nil)
					if request.Type == "exec" && mode == "normal" {
						channel.Write([]byte("hello"))
						channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
						return
					}
				}
			}()
		}
	}()
	return listener.Addr().String()
}
func TestLifetimeIncludesHandshakeAndChannels(t *testing.T) {
	for _, mode := range []string{"handshake", "command", "sftp"} {
		t.Run(mode, func(t *testing.T) {
			start := time.Now()
			client, err := Dial(endpoint(t, mode), &ssh.ClientConfig{User: "test", HostKeyCallback: ssh.InsecureIgnoreHostKey()}, 150*time.Millisecond)
			if mode == "handshake" {
				if err == nil {
					client.Close()
					t.Fatal("silent handshake accepted")
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				defer client.Close()
				if mode == "sftp" {
					session, e := sftp.NewClient(client)
					if e == nil {
						session.Close()
						t.Fatal("silent SFTP startup accepted")
					}
				} else {
					session, e := client.NewSession()
					if e != nil {
						t.Fatal(e)
					}
					defer session.Close()
					if _, e = session.CombinedOutput("test"); e == nil {
						t.Fatal("silent command succeeded")
					}
				}
			}
			if elapsed := time.Since(start); elapsed > time.Second {
				t.Fatalf("deadline not enforced: %v", elapsed)
			}
		})
	}
}
func TestNormalSSHCommand(t *testing.T) {
	client, err := Dial(endpoint(t, "normal"), &ssh.ClientConfig{User: "test", HostKeyCallback: ssh.InsecureIgnoreHostKey()}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	session, err := client.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	output, err := session.CombinedOutput("test")
	if err != nil || string(output) != "hello" {
		t.Fatalf("%q %v", output, err)
	}
}
