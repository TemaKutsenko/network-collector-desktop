// Package sshsrv — один SSH-сервер для двух транспортов: SFTP и SCP.
package sshsrv

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/subtle"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"network-collector/internal/backup"
	"network-collector/internal/devices"
	"network-collector/internal/events"
)

type Server struct {
	addr        string
	user, pass  string
	hostKeyPath string
	backup      *backup.Manager
	events      *events.Recorder
}

func NewServer(bind string, port int, user, pass, hostKeyPath string,
	bm *backup.Manager, ev *events.Recorder) *Server {
	return &Server{
		addr: net.JoinHostPort(bind, fmt.Sprint(port)),
		user: user, pass: pass, hostKeyPath: hostKeyPath,
		backup: bm, events: ev,
	}
}

func equal(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// hostKey загружает ключ сервера, а при первом запуске создаёт его.
func (s *Server) hostKey() (ssh.Signer, error) {
	if data, err := os.ReadFile(s.hostKeyPath); err == nil {
		return ssh.ParsePrivateKey(data)
	}
	key, err := rsa.GenerateKey(rand.Reader, 3072)
	if err != nil {
		return nil, err
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(key),
	})
	if err := os.MkdirAll(filepath.Dir(s.hostKeyPath), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(s.hostKeyPath, pemBytes, 0o600); err != nil {
		return nil, err
	}
	return ssh.ParsePrivateKey(pemBytes)
}

func (s *Server) config() (*ssh.ServerConfig, error) {
	signer, err := s.hostKey()
	if err != nil {
		return nil, fmt.Errorf("ключ SSH-сервера: %w", err)
	}
	cfg := &ssh.ServerConfig{}
	if s.user == "" {
		cfg.NoClientAuth = true
	} else {
		check := func(user, pass string) bool { return equal(user, s.user) && equal(pass, s.pass) }
		cfg.PasswordCallback = func(c ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
			if check(c.User(), string(pw)) {
				return nil, nil
			}
			s.events.Warn("ssh", "неверный логин/пароль от %s", c.RemoteAddr())
			return nil, errors.New("access denied")
		}
		cfg.KeyboardInteractiveCallback = func(c ssh.ConnMetadata, ch ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			answers, err := ch(c.User(), "", []string{"Password: "}, []bool{false})
			if err != nil {
				return nil, err
			}
			if len(answers) == 1 && check(c.User(), answers[0]) {
				return nil, nil
			}
			return nil, errors.New("access denied")
		}
	}
	cfg.AddHostKey(signer)
	return cfg, nil
}

func (s *Server) Run(ctx context.Context) error {
	cfg, err := s.config()
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", s.addr)
	if err != nil {
		return err
	}
	go func() {
		<-ctx.Done()
		ln.Close()
	}()
	s.events.Info("ssh", "SFTP/SCP слушает TCP %s", s.addr)
	for {
		nc, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return nil
			}
			time.Sleep(100 * time.Millisecond)
			continue
		}
		go s.handleConn(nc, cfg)
	}
}

func (s *Server) handleConn(nc net.Conn, cfg *ssh.ServerConfig) {
	defer nc.Close()
	_ = nc.SetDeadline(time.Now().Add(30 * time.Second))
	sconn, chans, reqs, err := ssh.NewServerConn(nc, cfg)
	if err != nil {
		return
	}
	_ = nc.SetDeadline(time.Time{})
	defer sconn.Close()
	go ssh.DiscardRequests(reqs)

	ip := ""
	if ta, ok := sconn.RemoteAddr().(*net.TCPAddr); ok {
		ip = devices.NormalizeIP(ta.IP.String())
	}

	for nch := range chans {
		if nch.ChannelType() != "session" {
			_ = nch.Reject(ssh.UnknownChannelType, "unsupported channel type")
			continue
		}
		ch, requests, err := nch.Accept()
		if err != nil {
			continue
		}
		go s.handleSession(ch, requests, ip)
	}
}

func drain(reqs <-chan *ssh.Request) {
	for r := range reqs {
		if r.WantReply {
			_ = r.Reply(false, nil)
		}
	}
}

func (s *Server) handleSession(ch ssh.Channel, reqs <-chan *ssh.Request, ip string) {
	for req := range reqs {
		switch req.Type {
		case "subsystem":
			var p struct{ Name string }
			if ssh.Unmarshal(req.Payload, &p) != nil || p.Name != "sftp" {
				_ = req.Reply(false, nil)
				continue
			}
			_ = req.Reply(true, nil)
			go drain(reqs)
			s.serveSFTP(ch, ip)
			return
		case "exec":
			var p struct{ Command string }
			if ssh.Unmarshal(req.Payload, &p) != nil || !isSCPSink(p.Command) {
				_ = req.Reply(false, nil)
				ch.Close()
				return
			}
			_ = req.Reply(true, nil)
			go drain(reqs)
			s.serveSCP(ch, ip)
			return
		default:
			if req.WantReply {
				_ = req.Reply(false, nil)
			}
		}
	}
}

// isSCPSink: команда вида «scp -t <путь>» — устройство загружает файл на сервер.
func isSCPSink(cmd string) bool {
	f := strings.Fields(cmd)
	if len(f) < 2 || path.Base(f[0]) != "scp" {
		return false
	}
	for _, t := range f[1:] {
		if strings.HasPrefix(t, "-") && strings.Contains(t, "t") {
			return true
		}
	}
	return false
}
