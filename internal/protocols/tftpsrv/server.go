package tftpsrv

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"time"

	"github.com/pin/tftp/v3"

	"network-collector/internal/backup"
	"network-collector/internal/devices"
	"network-collector/internal/events"
)

// Server принимает файлы по TFTP (WRQ) и передаёт их в BackupManager.
type Server struct {
	addr   string
	backup *backup.Manager
	events *events.Recorder
}

func NewServer(bind string, port int, bm *backup.Manager, ev *events.Recorder) *Server {
	return &Server{addr: net.JoinHostPort(bind, fmt.Sprint(port)), backup: bm, events: ev}
}

type limitedBuffer struct {
	bytes.Buffer
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > backup.MaxFileSize {
		return 0, errors.New("file too large")
	}
	return b.Buffer.Write(p)
}

func (s *Server) Run(ctx context.Context) error {
	srv := tftp.NewServer(nil, s.handleWrite) // чтение файлов с сервера отключено
	srv.SetTimeout(10 * time.Second)
	go func() {
		<-ctx.Done()
		srv.Shutdown()
	}()
	s.events.Info("tftp", "слушает UDP %s", s.addr)
	if err := srv.ListenAndServe(s.addr); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	return nil
}

func (s *Server) handleWrite(filename string, wt io.WriterTo) error {
	it, ok := wt.(tftp.IncomingTransfer)
	if !ok {
		return errors.New("cannot determine remote address")
	}
	remote := it.RemoteAddr()
	ip := devices.NormalizeIP(remote.IP.String())

	if err := s.backup.Allowed(ip); err != nil {
		s.events.Warn("tftp", "отказ в приёме от %s: %v", ip, err)
		return err
	}

	var buf limitedBuffer
	if _, err := wt.WriteTo(&buf); err != nil {
		s.events.Warn("tftp", "приём %s от %s прерван: %v", filename, ip, err)
		return err
	}
	_, err := s.backup.Receive(ip, "TFTP", filename, buf.Bytes())
	return err
}
