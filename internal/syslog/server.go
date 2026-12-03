package syslog

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"network-collector/internal/devices"
	"network-collector/internal/events"
	"network-collector/internal/storage"
)

type Server struct {
	addr    string
	devices *devices.Manager
	storage *storage.Manager
	repo    *MessageRepository
	events  *events.Recorder
	dropped uint64
}

func NewServer(bind string, port int, dm *devices.Manager, sm *storage.Manager,
	repo *MessageRepository, ev *events.Recorder) *Server {
	return &Server{
		addr:    net.JoinHostPort(bind, fmt.Sprint(port)),
		devices: dm,
		storage: sm,
		repo:    repo,
		events:  ev,
	}
}

type packet struct {
	ip  string
	raw string
}

// Run принимает UDP-пакеты и обрабатывает их пулом воркеров, пока не отменён ctx.
func (s *Server) Run(ctx context.Context) error {
	udpAddr, err := net.ResolveUDPAddr("udp", s.addr)
	if err != nil {
		return err
	}
	conn, err := net.ListenUDP("udp", udpAddr)
	if err != nil {
		return err
	}
	_ = conn.SetReadBuffer(4 << 20)
	go func() {
		<-ctx.Done()
		conn.Close()
	}()

	jobs := make(chan packet, 8192)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for p := range jobs {
				s.handle(p)
			}
		}()
	}

	s.events.Info("syslog", "слушает UDP %s", s.addr)

	buf := make([]byte, 65535)
	for {
		n, remote, err := conn.ReadFromUDP(buf)
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
			continue
		}
		p := packet{ip: devices.NormalizeIP(remote.IP.String()), raw: string(buf[:n])}
		select {
		case jobs <- p:
		default:
			if d := atomic.AddUint64(&s.dropped, 1); d%1000 == 1 {
				s.events.Warn("syslog", "очередь переполнена, потеряно сообщений: %d", d)
			}
		}
	}
	close(jobs)
	wg.Wait()
	return nil
}

func (s *Server) handle(p packet) {
	dev, known, err := s.devices.ResolveByIP(p.ip)
	if err != nil {
		s.events.Error("syslog", "поиск устройства %s: %v", p.ip, err)
		return
	}
	// Для известного устройства с выключенным Syslog сообщения не сохраняются.
	if known && !dev.SyslogEnabled {
		return
	}

	parsed := Parse(p.raw)
	m := &Message{
		SourceIP:   p.ip,
		Facility:   parsed.Facility,
		Severity:   parsed.Severity,
		Message:    parsed.Text,
		RawMessage: strings.ToValidUTF8(p.raw, "?"),
	}
	if known {
		id := dev.ID
		m.DeviceID = &id
	}
	if err := s.repo.Create(m); err != nil {
		s.events.Error("syslog", "запись в БД: %v", err)
	}

	var dir string
	if known {
		dir = s.storage.LogDirFor(dev)
	} else {
		dir = s.storage.UnknownLogDir(p.ip)
	}
	if err := s.storage.EnsureLogDir(dir); err != nil {
		s.events.Error("syslog", "%v", err)
		return
	}
	if err := appendLogLine(dir, p.ip, parsed); err != nil {
		s.events.Error("syslog", "запись в файл лога: %v", err)
	}
}

func appendLogLine(dir, ip string, p Parsed) error {
	now := time.Now()
	name := filepath.Join(dir, now.Format("2006-01-02")+".log")
	f, err := os.OpenFile(name, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	text := strings.NewReplacer("\r", " ", "\n", " ").Replace(p.Text)
	_, err = fmt.Fprintf(f, "%s [%s] [%s] %s\n", now.Format("2006-01-02 15:04:05"), p.Severity, ip, text)
	return err
}
