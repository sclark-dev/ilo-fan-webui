// SPDX-FileCopyrightText: 2026 Shane Clark
// SPDX-License-Identifier: AGPL-3.0-or-later

package ilo

import (
	"context"
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

const sshTimeout = 10 * time.Second

// CommandRunner sends commands to the patched iLO SSH interface.
type CommandRunner interface {
	RunAll(ctx context.Context, commands []string) error
}

// SSHClient runs commands over an SSH connection to iLO.
type SSHClient struct {
	addr        string
	username    string
	password    string
	dialContext func(ctx context.Context, network, addr string) (net.Conn, error)
}

// NewSSHClient creates a client for the given iLO host.
// Host may include a port; port 22 is used otherwise.
func NewSSHClient(host, username, password string) *SSHClient {
	return &SSHClient{
		addr:        sshAddr(host),
		username:    username,
		password:    password,
		dialContext: (&net.Dialer{Timeout: sshTimeout}).DialContext,
	}
}

// RunAll opens one SSH connection and runs each command in order.
func (c *SSHClient) RunAll(ctx context.Context, commands []string) error {
	if len(commands) == 0 {
		return nil
	}

	conn, err := c.dialContext(ctx, "tcp", c.addr)
	if err != nil {
		return fmt.Errorf("connect to iLO SSH: %w", err)
	}
	stop := context.AfterFunc(ctx, func() {
		_ = conn.Close()
	})
	defer stop()

	deadline := time.Now().Add(sshTimeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	_ = conn.SetDeadline(deadline)

	clientConn, chans, reqs, err := ssh.NewClientConn(conn, c.addr, c.clientConfig())
	if err != nil {
		_ = conn.Close()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("iLO SSH handshake: %w", err)
	}
	_ = conn.SetDeadline(time.Time{})

	client := ssh.NewClient(clientConn, chans, reqs)
	defer client.Close()

	for _, command := range commands {
		session, err := client.NewSession()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("open iLO SSH session: %w", err)
		}
		session.Stdout = io.Discard
		session.Stderr = io.Discard
		err = session.Run(command)
		_ = session.Close()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("run iLO SSH command %q: %w", command, err)
		}
	}

	return nil
}

func (c *SSHClient) clientConfig() *ssh.ClientConfig {
	cfg := &ssh.ClientConfig{
		User: c.username,
		Auth: []ssh.AuthMethod{ssh.Password(c.password)},
		// iLO host keys are not managed or verified by this tool.
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         sshTimeout,
	}
	// iLO 4 disconnects during the handshake if a KEXINIT name-list field is
	// longer than 512 bytes. Keep these lists limited to algorithms iLO 4
	// supports instead of x/crypto's large default offer.
	cfg.HostKeyAlgorithms = []string{ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSA}
	cfg.KeyExchanges = []string{ssh.InsecureKeyExchangeDH14SHA1}
	cfg.Ciphers = []string{ssh.CipherAES256CTR}
	cfg.MACs = []string{ssh.HMACSHA256}
	return cfg
}

func sshAddr(host string) string {
	host = strings.TrimRight(strings.TrimSpace(host), "/")
	if strings.Contains(host, "://") {
		host = host[strings.Index(host, "://")+3:]
	}
	if hostName, port, err := net.SplitHostPort(host); err == nil && hostName != "" && port != "" {
		return net.JoinHostPort(hostName, port)
	}
	host = strings.TrimPrefix(host, "[")
	host = strings.TrimSuffix(host, "]")
	return net.JoinHostPort(host, "22")
}
