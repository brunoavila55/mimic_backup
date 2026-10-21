package ssh

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"golang.org/x/crypto/ssh"
	"io"
	"mimic/pkg/sshclient"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRemoteOutputLimits(t *testing.T) {
	for _, payload := range []string{strings.Repeat("x", maxConfigBytes+1), strings.Repeat("x\n", 20000)} {
		var output limitedBuffer
		if _, err := output.Write([]byte("safe\n")); err != nil {
			t.Fatal(err)
		}
		if _, err := output.Write([]byte(payload)); err == nil {
			t.Fatal("unbounded remote output accepted")
		}
		if output.String() != "safe\n" {
			t.Fatal("partial oversized input was retained")
		}
	}
}
func TestCombinedOutputConcurrentWrites(t *testing.T) {
	var output limitedBuffer
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				if _, err := output.Write([]byte("data\n")); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	if output.Len() != 1000 {
		t.Fatalf("lost stdout/stderr: %d", output.Len())
	}
}

func TestStreamCopyCannotBypassOutputLimit(t *testing.T) {
	var output limitedBuffer
	// A reader without WriterTo exercises io.Copy's destination ReaderFrom path.
	_, err := io.Copy(&output, struct{ io.Reader }{bytes.NewReader(bytes.Repeat([]byte("x"), maxConfigBytes+1))})
	if err == nil || output.Len() > maxConfigBytes {
		t.Fatal("stream copy bypassed output limit")
	}
}

func TestRemoteCommandsRespectLimitsAndKeepNormalOutput(t *testing.T) {
	for _, mode := range []string{"normal", "silent", "stream", "oversized"} {
		t.Run(mode, func(t *testing.T) {
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			_, key, _ := ed25519.GenerateKey(rand.Reader)
			signer, _ := ssh.NewSignerFromKey(key)
			serverConfig := &ssh.ServerConfig{NoClientAuth: true}
			serverConfig.AddHostKey(signer)
			go func() {
				raw, err := listener.Accept()
				if err != nil {
					return
				}
				defer raw.Close()
				conn, channels, requests, err := ssh.NewServerConn(raw, serverConfig)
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
							if request.Type != "shell" && request.Type != "exec" {
								continue
							}
							switch mode {
							case "normal":
								channel.Write([]byte("hello\n"))
								channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
								return
							case "oversized":
								channel.Write(bytes.Repeat([]byte("x"), maxConfigBytes+1))
								channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
								return
							case "stream":
								for {
									if _, err := channel.Write([]byte("x")); err != nil {
										return
									}
									time.Sleep(time.Millisecond)
								}
							}
						}
					}()
				}
			}()
			client, err := sshclient.Dial(listener.Addr().String(), &ssh.ClientConfig{User: "test", HostKeyCallback: ssh.InsecureIgnoreHostKey()}, 500*time.Millisecond)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			service := &SSHService{}
			start := time.Now()
			var output string
			if mode == "silent" || mode == "stream" {
				output, err = service.RunInteractiveCommand(client, nil, "test")
			} else {
				output, err = service.RunExecCommand(client, nil, "test")
			}
			if mode == "normal" {
				if err != nil || output != "hello\n" {
					t.Fatalf("ordinary output lost: %q %v", output, err)
				}
			} else if err == nil {
				t.Fatalf("%s remote command accepted", mode)
			}
			if time.Since(start) > 2*time.Second {
				t.Fatal("command exceeded absolute lifetime")
			}
		})
	}
}
