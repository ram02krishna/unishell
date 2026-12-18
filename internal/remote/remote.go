// Package remote implements `remote user@host` SSH sessions using
// golang.org/x/crypto/ssh with strict known_hosts host key verification and
// cross-dialect translation targeting the remote host OS.
package remote

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ram02krishna/unishell/internal/builtins"
	"github.com/ram02krishna/unishell/internal/dialect"
	"github.com/ram02krishna/unishell/internal/dialect/mac"
	"github.com/ram02krishna/unishell/internal/lexer"
	"github.com/ram02krishna/unishell/internal/translate"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

// Target identifies the parsed SSH destination from `remote [flags] user@host`.
type Target struct {
	User         string
	Host         string
	Port         string
	IdentityFile string
	KnownHosts   string
}

// Config configures an SSH remote session.
type Config struct {
	Target          Target
	Env             *builtins.Env
	AuthMethods     []ssh.AuthMethod
	KnownHostsPath  string
	Timeout         time.Duration
	ConfirmUnsafe   func(reason, cmd string) bool
	SuppressPrompt  bool
	OverrideHostKey ssh.HostKeyCallback // only for internal tests when testing custom verifiers; never set InsecureIgnoreHostKey in production
}

// ParseArgs parses `remote [-p port] [-i keyfile] user@host` arguments.
func ParseArgs(args []string) (Target, error) {
	var t Target
	t.Port = "22"

	for i := 0; i < len(args); i++ {
		a := args[i]
		switch a {
		case "-p", "--port":
			if i+1 >= len(args) {
				return Target{}, fmt.Errorf("missing port after %s", a)
			}
			t.Port = args[i+1]
			i++
		case "-i", "--identity":
			if i+1 >= len(args) {
				return Target{}, fmt.Errorf("missing key path after %s", a)
			}
			t.IdentityFile = args[i+1]
			i++
		case "--known-hosts":
			if i+1 >= len(args) {
				return Target{}, fmt.Errorf("missing known_hosts path after %s", a)
			}
			t.KnownHosts = args[i+1]
			i++
		default:
			if strings.HasPrefix(a, "-") {
				return Target{}, fmt.Errorf("unknown flag %q", a)
			}
			if t.Host != "" {
				return Target{}, fmt.Errorf("unexpected argument %q", a)
			}
			userPart, hostPart, hasAt := strings.Cut(a, "@")
			if !hasAt || userPart == "" || hostPart == "" {
				return Target{}, fmt.Errorf("expected user@host target, got %q", a)
			}
			t.User = userPart
			if h, p, err := net.SplitHostPort(hostPart); err == nil {
				t.Host = h
				if p != "" {
					t.Port = p
				}
			} else {
				t.Host = hostPart
			}
		}
	}

	if t.Host == "" || t.User == "" {
		return Target{}, fmt.Errorf("usage: remote [-p port] [-i identity_file] user@host")
	}
	return t, nil
}

// DefaultKnownHostsPath returns $UNISHELL_KNOWN_HOSTS or ~/.ssh/known_hosts.
func DefaultKnownHostsPath() (string, error) {
	if override := strings.TrimSpace(os.Getenv("UNISHELL_KNOWN_HOSTS")); override != "" {
		return override, nil
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", fmt.Errorf("cannot resolve home directory for known_hosts: %w", err)
	}
	return filepath.Join(home, ".ssh", "known_hosts"), nil
}

// StrictHostKeyCallback loads known_hosts and returns a strict host key
// verifier. It never skips host-key verification.
func StrictHostKeyCallback(knownHostsPath string) (ssh.HostKeyCallback, error) {
	if knownHostsPath == "" {
		var err error
		knownHostsPath, err = DefaultKnownHostsPath()
		if err != nil {
			return nil, err
		}
	}
	if _, err := os.Stat(knownHostsPath); err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("known_hosts file not found at %s (add trusted host key with ssh-keyscan before connecting)", filepath.ToSlash(knownHostsPath))
		}
		return nil, fmt.Errorf("cannot read known_hosts at %s: %w", filepath.ToSlash(knownHostsPath), err)
	}
	cb, err := knownhosts.New(knownHostsPath)
	if err != nil {
		return nil, fmt.Errorf("invalid known_hosts file %s: %w", filepath.ToSlash(knownHostsPath), err)
	}
	return cb, nil
}

// Connect establishes an authenticated SSH connection verifying host identity
// against known_hosts.
func Connect(ctx context.Context, cfg Config) (*ssh.Client, error) {
	khPath := cfg.KnownHostsPath
	if khPath == "" {
		khPath = cfg.Target.KnownHosts
	}
	hostKeyCB := cfg.OverrideHostKey
	if hostKeyCB == nil {
		var err error
		hostKeyCB, err = StrictHostKeyCallback(khPath)
		if err != nil {
			return nil, err
		}
	}

	auths := cfg.AuthMethods
	if len(auths) == 0 {
		auths = loadDefaultAuthMethods(cfg.Target.IdentityFile)
	}
	if len(auths) == 0 {
		return nil, fmt.Errorf("no SSH authentication keys available (pass -i <keyfile> or add ~/.ssh/id_ed25519)")
	}

	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}

	clientCfg := &ssh.ClientConfig{
		User:            cfg.Target.User,
		Auth:            auths,
		HostKeyCallback: hostKeyCB,
		Timeout:         timeout,
	}

	addr := net.JoinHostPort(cfg.Target.Host, cfg.Target.Port)
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("ssh connect %s: %w", addr, err)
	}

	sshConn, chans, reqs, err := ssh.NewClientConn(conn, addr, clientCfg)
	if err != nil {
		_ = conn.Close()
		var keyErr *knownhosts.KeyError
		if errors.As(err, &keyErr) {
			if len(keyErr.Want) == 0 {
				return nil, fmt.Errorf("host key verification failed for %s: host is not in known_hosts (add trusted key first)", addr)
			}
			return nil, fmt.Errorf("WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED for %s: known_hosts mismatch", addr)
		}
		return nil, fmt.Errorf("ssh handshake %s: %w", addr, err)
	}
	return ssh.NewClient(sshConn, chans, reqs), nil
}

func loadDefaultAuthMethods(identityFile string) []ssh.AuthMethod {
	var methods []ssh.AuthMethod

	if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
		if agentConn, err := net.Dial("unix", sock); err == nil {
			methods = append(methods, ssh.PublicKeysCallback(agent.NewClient(agentConn).Signers))
		}
	}

	var keyPaths []string
	if identityFile != "" {
		keyPaths = append(keyPaths, identityFile)
	} else if home, err := os.UserHomeDir(); err == nil && home != "" {
		for _, name := range []string{"id_ed25519", "id_ecdsa", "id_rsa"} {
			keyPaths = append(keyPaths, filepath.Join(home, ".ssh", name))
		}
	}

	var signers []ssh.Signer
	for _, p := range keyPaths {
		// Read private key transiently without logging or storing raw key bytes.
		pemBytes, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		signer, err := ssh.ParsePrivateKey(pemBytes)
		if err == nil {
			signers = append(signers, signer)
		}
	}
	if len(signers) > 0 {
		methods = append(methods, ssh.PublicKeys(signers...))
	}
	return methods
}

// DetectRemoteOS probes the connected SSH host and normalizes its OS to
// "linux", "darwin", or "windows".
func DetectRemoteOS(ctx context.Context, client *ssh.Client) (string, error) {
	sess, err := client.NewSession()
	if err != nil {
		return "", err
	}
	defer func() { _ = sess.Close() }()

	var out bytes.Buffer
	sess.Stdout = &out
	sess.Stderr = io.Discard

	done := make(chan error, 1)
	go func() {
		done <- sess.Run("uname -s || cmd /c ver")
	}()

	select {
	case <-ctx.Done():
		_ = sess.Close()
		return "", ctx.Err()
	case runErr := <-done:
		_ = runErr
	}

	raw := strings.ToLower(out.String())
	switch {
	case strings.Contains(raw, "darwin"):
		return "darwin", nil
	case strings.Contains(raw, "windows") || strings.Contains(raw, "mingw") || strings.Contains(raw, "cygwin"):
		return "windows", nil
	default:
		return "linux", nil
	}
}

// TranslateForRemote translates a user command line typed in any UniShell
// dialect into a command string tailored for remoteOS ("linux", "darwin", "windows").
func TranslateForRemote(rawDialect dialect.Dialect, remoteOS, line string) (commandStr string, args []string, inv builtins.Invocation, note string, err error) {
	tokens, lexErr := lexer.Lex(line)
	if lexErr != nil {
		return "", nil, builtins.Invocation{}, "", lexErr
	}
	for _, tok := range tokens {
		if tok.Kind == lexer.TokenEOF {
			break
		}
		if tok.Kind != lexer.TokenWord {
			// Pass pipelines/complex shell lines directly through to the remote shell.
			return strings.TrimSpace(line), nil, builtins.Invocation{}, "", nil
		}
		args = append(args, expandedTokenPlaceholder(tok))
	}
	if len(args) == 0 {
		return "", nil, builtins.Invocation{}, "", nil
	}

	activeDial := dialect.Resolve(rawDialect, args[0], remoteOS)
	if activeDial == dialect.Mac {
		if plan, ok := mac.Resolve(remoteOS, args, remoteLookPath(remoteOS)); ok {
			if plan.Unsupported {
				return "", args, builtins.Invocation{}, "", errors.New(plan.Hint)
			}
			fullArgs := append([]string{plan.Command}, plan.Args...)
			return formatCommandForOS(remoteOS, fullArgs), args, builtins.Invocation{Cmd: plan.Command, Args: plan.Args}, plan.Note, nil
		}
	}

	translated, tErr := translate.Translate(activeDial, args)
	if tErr != nil {
		return "", args, builtins.Invocation{}, "", tErr
	}
	remoteCmdArgs := renderCanonicalForRemoteOS(translated, remoteOS)
	return formatCommandForOS(remoteOS, remoteCmdArgs), args, translated, "", nil
}

func expandedTokenPlaceholder(tok lexer.Token) string {
	var b strings.Builder
	for _, p := range tok.Parts {
		switch p.Kind {
		case lexer.PartVar:
			if p.Braced {
				b.WriteString("${" + p.Value + "}")
			} else {
				b.WriteString("$" + p.Value)
			}
		case lexer.PartCmdSub:
			b.WriteString("$(" + p.Value + ")")
		default:
			b.WriteString(p.Value)
		}
	}
	if b.Len() == 0 {
		return tok.Raw
	}
	return b.String()
}

func remoteLookPath(remoteOS string) func(string) (string, error) {
	return func(bin string) (string, error) {
		switch remoteOS {
		case "linux":
			switch bin {
			case "xdg-open", "xclip", "espeak", "systemd-inhibit", "lsb_release", "lshw", "lsblk", "systemctl", "gsettings", "nmcli", "hostnamectl", "upower", "locate":
				return "/usr/bin/" + bin, nil
			}
		case "windows":
			switch bin {
			case "cmd", "clip", "powershell", "ver", "systeminfo", "diskpart", "sc", "reg", "netsh", "hostname", "powercfg", "where":
				return bin, nil
			}
		}
		return "", fmt.Errorf("not available on %s", remoteOS)
	}
}

func renderCanonicalForRemoteOS(inv builtins.Invocation, remoteOS string) []string {
	switch inv.Cmd {
	case "ls":
		out := make([]string, 0, 1+len(inv.Args))
		out = append(out, "ls")
		if remoteOS == "windows" {
			out[0] = "dir"
		}
		out = append(out, inv.Args...)
		return out
	case "netinfo":
		if remoteOS == "windows" {
			return []string{"ipconfig"}
		}
		if remoteOS == "darwin" {
			return []string{"ifconfig"}
		}
		return []string{"ip", "addr"}
	case "ps":
		if remoteOS == "windows" {
			return []string{"tasklist"}
		}
		if remoteOS == "darwin" {
			return append([]string{"ps", "aux"}, inv.Args...)
		}
		return append([]string{"ps", "-ef"}, inv.Args...)
	case "clear":
		if remoteOS == "windows" {
			return []string{"cls"}
		}
		return []string{"clear"}
	default:
		out := make([]string, 0, 1+len(inv.Args))
		out = append(out, inv.Cmd)
		out = append(out, inv.Args...)
		return out
	}
}

func formatCommandForOS(remoteOS string, args []string) string {
	quoted := make([]string, 0, len(args))
	for _, a := range args {
		if remoteOS == "windows" {
			quoted = append(quoted, quoteCmdArg(a))
		} else {
			quoted = append(quoted, quotePOSIXArg(a))
		}
	}
	return strings.Join(quoted, " ")
}

func quotePOSIXArg(s string) string {
	if s == "" {
		return "''"
	}
	if !strings.ContainsAny(s, " \t\r\n'\"\\$`!*?[](){};&|<>") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func quoteCmdArg(s string) string {
	if s == "" {
		return `""`
	}
	if !strings.ContainsAny(s, " \t\"&|<>^") {
		return s
	}
	return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
}

// RunSession connects to the target SSH server, detects the remote OS, and
// runs commands read line-by-line from streams.In translated for remoteOS.
func RunSession(ctx context.Context, cfg Config, streams builtins.IO) int {
	streams = streams.Normalize()
	if cfg.Env == nil {
		cfg.Env = builtins.NewEnvFromOS()
	}

	client, err := Connect(ctx, cfg)
	if err != nil {
		fmt.Fprintf(streams.Err, "remote: %v\n", err)
		return 1
	}
	defer func() { _ = client.Close() }()

	remoteOS, err := DetectRemoteOS(ctx, client)
	if err != nil {
		fmt.Fprintf(streams.Err, "remote: OS detection failed: %v\n", err)
		return 1
	}
	if !cfg.SuppressPrompt {
		fmt.Fprintf(streams.Err, "Connected to %s@%s (%s). Type 'exit' to disconnect.\n", cfg.Target.User, cfg.Target.Host, remoteOS)
	}

	reader := bufio.NewReader(streams.In)
	lastCode := 0

	for {
		if ctx.Err() != nil {
			return 130
		}
		if !cfg.SuppressPrompt {
			fmt.Fprintf(streams.Out, "[remote %s@%s (%s)]> ", cfg.Target.User, cfg.Target.Host, remoteOS)
		}

		line, readErr := reader.ReadString('\n')
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			if trimmed == "exit" || trimmed == "quit" || trimmed == "logout" {
				return lastCode
			}
			if strings.HasPrefix(trimmed, "dialect ") {
				mode := strings.TrimSpace(strings.TrimPrefix(trimmed, "dialect "))
				cfg.Env.SetDialect(mode)
				fmt.Fprintf(streams.Out, "dialect: %s\n", cfg.Env.RawDialect())
				if readErr == nil {
					continue
				}
			} else if trimmed == "dialect" {
				fmt.Fprintf(streams.Out, "dialect: %s\n", cfg.Env.RawDialect())
				if readErr == nil {
					continue
				}
			} else {
				rawDial, _ := dialect.Parse(cfg.Env.RawDialect())
				remoteCmd, _, _, note, tErr := TranslateForRemote(rawDial, remoteOS, trimmed)
				if tErr != nil {
					fmt.Fprintf(streams.Err, "remote: %v\n", tErr)
					lastCode = 2
				} else if remoteCmd != "" {
					if note != "" {
						fmt.Fprintln(streams.Err, note)
					}
					if cfg.ConfirmUnsafe != nil && !cfg.ConfirmUnsafe("potentially destructive remote command", remoteCmd) {
						lastCode = 1
					} else {
						lastCode = runRemoteCommand(ctx, client, remoteCmd, streams)
					}
				}
			}
		}

		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return lastCode
			}
			fmt.Fprintf(streams.Err, "remote: read error: %v\n", readErr)
			return 1
		}
	}
}

func runRemoteCommand(ctx context.Context, client *ssh.Client, command string, streams builtins.IO) int {
	sess, err := client.NewSession()
	if err != nil {
		fmt.Fprintf(streams.Err, "remote: session error: %v\n", err)
		return 1
	}
	defer func() { _ = sess.Close() }()

	sess.Stdout = streams.Out
	sess.Stderr = streams.Err

	done := make(chan error, 1)
	go func() {
		done <- sess.Run(command)
	}()

	select {
	case <-ctx.Done():
		_ = sess.Close()
		return 130
	case runErr := <-done:
		if runErr == nil {
			return 0
		}
		var exitErr *ssh.ExitError
		if errors.As(runErr, &exitErr) {
			return exitErr.ExitStatus()
		}
		fmt.Fprintf(streams.Err, "remote: %v\n", runErr)
		return 1
	}
}
