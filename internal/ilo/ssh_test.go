// SPDX-FileCopyrightText: 2026 Shane Clark
// SPDX-License-Identifier: AGPL-3.0-or-later

package ilo

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"
)

func newTestSSHClient(t *testing.T, password string, exitCode uint32) (func(context.Context, string, string) (net.Conn, error), func() []string) {
	t.Helper()

	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate host key: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(privateKey)
	if err != nil {
		t.Fatalf("create signer: %v", err)
	}

	var mu sync.Mutex
	var commands []string

	serverConfig := &ssh.ServerConfig{
		PasswordCallback: func(metadata ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
			if metadata.User() == "admin" && string(pw) == password {
				return nil, nil
			}
			return nil, ssh.ErrNoAuth
		},
	}
	serverConfig.AddHostKey(signer)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen for test SSH server: %v", err)
	}
	t.Cleanup(func() {
		_ = listener.Close()
	})

	go func() {
		for {
			serverConn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer serverConn.Close()
				conn, chans, reqs, err := ssh.NewServerConn(serverConn, serverConfig)
				if err != nil {
					return
				}
				defer conn.Close()
				go ssh.DiscardRequests(reqs)

				for newChannel := range chans {
					if newChannel.ChannelType() != "session" {
						_ = newChannel.Reject(ssh.UnknownChannelType, "unsupported channel")
						continue
					}
					channel, requests, err := newChannel.Accept()
					if err != nil {
						return
					}
					go func() {
						defer channel.Close()
						for req := range requests {
							if req.Type != "exec" {
								_ = req.Reply(false, nil)
								continue
							}
							var payload struct {
								Command string
							}
							if err := ssh.Unmarshal(req.Payload, &payload); err != nil {
								_ = req.Reply(false, nil)
								continue
							}
							mu.Lock()
							commands = append(commands, payload.Command)
							mu.Unlock()
							_ = req.Reply(true, nil)
							_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct {
								Status uint32
							}{Status: exitCode}))
							return
						}
					}()
				}
			}()
		}
	}()

	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", listener.Addr().String())
	}

	return dial, func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := make([]string, len(commands))
		copy(out, commands)
		return out
	}
}

func TestSSHClientOffersShortILO4Algorithms(t *testing.T) {
	cfg := NewSSHClient("ilo.local", "admin", "secret").clientConfig()

	if want := []string{ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSA}; !slices.Equal(cfg.HostKeyAlgorithms, want) {
		t.Errorf("HostKeyAlgorithms = %v, want %v", cfg.HostKeyAlgorithms, want)
	}
	if want := []string{ssh.InsecureKeyExchangeDH14SHA1}; !slices.Equal(cfg.KeyExchanges, want) {
		t.Errorf("KeyExchanges = %v, want %v", cfg.KeyExchanges, want)
	}
	if want := []string{ssh.CipherAES256CTR}; !slices.Equal(cfg.Ciphers, want) {
		t.Errorf("Ciphers = %v, want %v", cfg.Ciphers, want)
	}
	if want := []string{ssh.HMACSHA256}; !slices.Equal(cfg.MACs, want) {
		t.Errorf("MACs = %v, want %v", cfg.MACs, want)
	}

	lists := map[string][]string{
		"HostKeyAlgorithms": cfg.HostKeyAlgorithms,
		"KeyExchanges":      cfg.KeyExchanges,
		"Ciphers":           cfg.Ciphers,
		"MACs":              cfg.MACs,
	}
	for name, list := range lists {
		if length := len(strings.Join(list, ",")); length >= 512 {
			t.Errorf("%s name-list length = %d, must be under 512 bytes for iLO 4", name, length)
		}
	}
}

func TestSSHClientRunAll(t *testing.T) {
	dial, commands := newTestSSHClient(t, "secret", 0)
	client := &SSHClient{
		addr:        "test",
		username:    "admin",
		password:    "secret",
		dialContext: dial,
	}

	if err := client.RunAll(context.Background(), []string{"fan p 0 max 39", "fan p 0 min 255"}); err != nil {
		t.Fatalf("RunAll() error = %v", err)
	}

	got := commands()
	want := []string{"fan p 0 max 39", "fan p 0 min 255"}
	if len(got) != len(want) {
		t.Fatalf("commands = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("command[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestSSHClientErrors(t *testing.T) {
	dial, _ := newTestSSHClient(t, "secret", 1)
	client := &SSHClient{
		addr:        "test",
		username:    "admin",
		password:    "secret",
		dialContext: dial,
	}
	err := client.RunAll(context.Background(), []string{"fan p 0 max 39"})
	if err == nil || !strings.Contains(err.Error(), "status 1") {
		t.Fatalf("RunAll() error = %v, want non-zero exit status error", err)
	}

	badAuthDial, _ := newTestSSHClient(t, "other", 0)
	badAuth := &SSHClient{
		addr:        "test",
		username:    "admin",
		password:    "secret",
		dialContext: badAuthDial,
	}
	if err := badAuth.RunAll(context.Background(), []string{"fan p 0 max 39"}); err == nil {
		t.Fatal("RunAll() with wrong password succeeded, want error")
	}
}

func TestSSHClientRunAllEmpty(t *testing.T) {
	called := false
	client := &SSHClient{
		dialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			called = true
			return nil, nil
		},
	}
	if err := client.RunAll(context.Background(), nil); err != nil {
		t.Fatalf("RunAll(nil) error = %v", err)
	}
	if called {
		t.Error("RunAll(nil) dialed SSH, want no connection")
	}
}

func TestSSHAddr(t *testing.T) {
	tests := []struct {
		host string
		want string
	}{
		{host: "192.168.1.69", want: "192.168.1.69:22"},
		{host: "192.168.1.69:2222", want: "192.168.1.69:2222"},
		{host: "https://ilo.example.com", want: "ilo.example.com:22"},
		{host: "ilo.example.com/", want: "ilo.example.com:22"},
		{host: "::1", want: "[::1]:22"},
		{host: "[::1]:2222", want: "[::1]:2222"},
	}
	for _, tc := range tests {
		if got := sshAddr(tc.host); got != tc.want {
			t.Errorf("sshAddr(%q) = %q, want %q", tc.host, got, tc.want)
		}
	}
}
