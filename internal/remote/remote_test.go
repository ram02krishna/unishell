package remote

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ram02krishna/unishell/internal/builtins"
	"github.com/ram02krishna/unishell/internal/dialect"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func generateTestSigner(t *testing.T) ssh.Signer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatalf("NewSignerFromKey: %v", err)
	}
	return signer
}

func startMockSSHServer(t *testing.T, hostSigner ssh.Signer, allowedUserPub ssh.PublicKey, remoteOS string) (addr string, receivedCmds *[]string, mu *sync.Mutex, closeFn func()) {
	t.Helper()
	var cmdsMu sync.Mutex
	var cmds []string

	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if bytes.Equal(key.Marshal(), allowedUserPub.Marshal()) {
				return &ssh.Permissions{}, nil
			}
			return nil, fmt.Errorf("unauthorized public key")
		},
	}
	cfg.AddHostKey(hostSigner)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go handleMockSSHConn(conn, cfg, remoteOS, &cmdsMu, &cmds)
		}
	}()

	return ln.Addr().String(), &cmds, &cmdsMu, func() {
		_ = ln.Close()
		<-done
	}
}

func handleMockSSHConn(conn net.Conn, cfg *ssh.ServerConfig, remoteOS string, mu *sync.Mutex, cmds *[]string) {
	sshConn, chans, reqs, err := ssh.NewServerConn(conn, cfg)
	if err != nil {
		return
	}
	defer func() { _ = sshConn.Close() }()
	go ssh.DiscardRequests(reqs)

	for newChan := range chans {
		if newChan.ChannelType() != "session" {
			_ = newChan.Reject(ssh.UnknownChannelType, "unknown channel type")
			continue
		}
		ch, chReqs, err := newChan.Accept()
		if err != nil {
			continue
		}
		go func(c ssh.Channel, in <-chan *ssh.Request) {
			defer func() { _ = c.Close() }()
			for req := range in {
				if req.Type != "exec" {
					if req.WantReply {
						_ = req.Reply(false, nil)
					}
					continue
				}
				if req.WantReply {
					_ = req.Reply(true, nil)
				}
				var cmdText string
				if len(req.Payload) >= 4 {
					n := binary.BigEndian.Uint32(req.Payload[:4])
					if int(n)+4 <= len(req.Payload) {
						cmdText = string(req.Payload[4 : 4+n])
					}
				}
				if strings.HasPrefix(cmdText, "uname -s") {
					switch remoteOS {
					case "darwin":
						_, _ = c.Write([]byte("Darwin\n"))
					case "windows":
						_, _ = c.Write([]byte("Microsoft Windows [Version 10.0]\n"))
					default:
						_, _ = c.Write([]byte("Linux\n"))
					}
				} else {
					mu.Lock()
					*cmds = append(*cmds, cmdText)
					mu.Unlock()
					_, _ = fmt.Fprintf(c, "exec:%s\n", cmdText)
				}
				var status [4]byte
				binary.BigEndian.PutUint32(status[:], 0)
				_, _ = c.SendRequest("exit-status", false, status[:])
				return
			}
		}(ch, chReqs)
	}
}

func TestParseArgs(t *testing.T) {
	tgt, err := ParseArgs([]string{"-p", "2222", "-i", "/tmp/id_test", "alice@example.org"})
	if err != nil {
		t.Fatalf("ParseArgs: %v", err)
	}
	if tgt.User != "alice" || tgt.Host != "example.org" || tgt.Port != "2222" || tgt.IdentityFile != "/tmp/id_test" {
		t.Fatalf("unexpected target: %#v", tgt)
	}
	if _, err := ParseArgs([]string{"badhost"}); err == nil {
		t.Fatal("expected error for missing user@")
	}
}

func TestStrictKnownHostsAndRemoteSession(t *testing.T) {
	hostSigner := generateTestSigner(t)
	wrongHostSigner := generateTestSigner(t)
	userSigner := generateTestSigner(t)

	addr, receivedCmds, cmdsMu, stopServer := startMockSSHServer(t, hostSigner, userSigner.PublicKey(), "linux")
	defer stopServer()
	host, port, _ := net.SplitHostPort(addr)

	tmpDir := t.TempDir()
	missingKH := filepath.Join(tmpDir, "missing_known_hosts")

	// 1. Missing known_hosts must be rejected (never skip host key verification).
	_, err := Connect(context.Background(), Config{
		Target:         Target{User: "tester", Host: host, Port: port},
		AuthMethods:    []ssh.AuthMethod{ssh.PublicKeys(userSigner)},
		KnownHostsPath: missingKH,
	})
	if err == nil || !strings.Contains(err.Error(), "known_hosts") {
		t.Fatalf("expected strict known_hosts rejection when file missing, got: %v", err)
	}

	// 2. Mismatched host key in known_hosts must be rejected.
	wrongKH := filepath.Join(tmpDir, "wrong_known_hosts")
	wrongLine := knownhosts.Line([]string{addr}, wrongHostSigner.PublicKey()) + "\n"
	if err := os.WriteFile(wrongKH, []byte(wrongLine), 0o600); err != nil {
		t.Fatalf("WriteFile wrong_known_hosts: %v", err)
	}
	_, err = Connect(context.Background(), Config{
		Target:         Target{User: "tester", Host: host, Port: port},
		AuthMethods:    []ssh.AuthMethod{ssh.PublicKeys(userSigner)},
		KnownHostsPath: wrongKH,
	})
	if err == nil || !strings.Contains(err.Error(), "CHANGED") {
		t.Fatalf("expected host key mismatch error, got: %v", err)
	}

	// 3. Trusted known_hosts succeeds and translates dialects for remote Linux host.
	goodKH := filepath.Join(tmpDir, "known_hosts")
	goodLine := knownhosts.Line([]string{addr}, hostSigner.PublicKey()) + "\n"
	if err := os.WriteFile(goodKH, []byte(goodLine), 0o600); err != nil {
		t.Fatalf("WriteFile known_hosts: %v", err)
	}

	env := builtins.NewEnv(nil)
	var out, errBuf bytes.Buffer
	script := strings.Join([]string{
		"dir /a",
		"Get-ChildItem -Force",
		"dialect mac",
		"pbcopy",
		"exit",
	}, "\n") + "\n"

	code := RunSession(context.Background(), Config{
		Target:         Target{User: "tester", Host: host, Port: port},
		Env:            env,
		AuthMethods:    []ssh.AuthMethod{ssh.PublicKeys(userSigner)},
		KnownHostsPath: goodKH,
		SuppressPrompt: true,
	}, builtins.IO{
		In:  strings.NewReader(script),
		Out: &out,
		Err: &errBuf,
	})
	if code != 0 {
		t.Fatalf("RunSession exit = %d, stderr=%q", code, errBuf.String())
	}

	cmdsMu.Lock()
	gotCmds := append([]string(nil), *receivedCmds...)
	cmdsMu.Unlock()

	if len(gotCmds) != 3 {
		t.Fatalf("received %d remote commands, want 3: %#v", len(gotCmds), gotCmds)
	}
	if gotCmds[0] != "ls -a" {
		t.Fatalf("cmd[0] = %q, want %q", gotCmds[0], "ls -a")
	}
	if gotCmds[1] != "ls -a" {
		t.Fatalf("cmd[1] = %q, want %q", gotCmds[1], "ls -a")
	}
	if !strings.HasPrefix(gotCmds[2], "xclip") {
		t.Fatalf("cmd[2] = %q, want xclip mapped from pbcopy", gotCmds[2])
	}
	if !strings.Contains(errBuf.String(), "pbcopy ->") {
		t.Fatalf("expected mac mapping note in stderr, got %q", errBuf.String())
	}
}

func TestTranslateForRemoteTargets(t *testing.T) {
	cmd, _, _, _, err := TranslateForRemote(dialect.Cmd, "darwin", "ipconfig")
	if err != nil || cmd != "ifconfig" {
		t.Fatalf("cmd ipconfig on darwin = (%q, %v), want ifconfig", cmd, err)
	}
	cmd, _, _, _, err = TranslateForRemote(dialect.PowerShell, "linux", "Get-NetIPConfiguration")
	if err != nil || cmd != "ip addr" {
		t.Fatalf("ps Get-NetIPConfiguration on linux = (%q, %v), want 'ip addr'", cmd, err)
	}
}
