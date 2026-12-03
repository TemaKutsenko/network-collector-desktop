package sshsrv

import (
	"errors"
	"io"
	"os"
	"path"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"network-collector/internal/backup"
)

type sftpHandler struct {
	srv *Server
	ip  string
}

func (s *Server) serveSFTP(ch ssh.Channel, ip string) {
	defer ch.Close()
	h := &sftpHandler{srv: s, ip: ip}
	rs := sftp.NewRequestServer(ch, sftp.Handlers{FileGet: h, FilePut: h, FileCmd: h, FileList: h})
	if err := rs.Serve(); err != nil && !errors.Is(err, io.EOF) {
		s.events.Warn("sftp", "сессия %s завершилась: %v", ip, err)
	}
	_ = rs.Close()
}

// Скачивание файлов с сервера запрещено.
func (h *sftpHandler) Fileread(r *sftp.Request) (io.ReaderAt, error) {
	return nil, sftp.ErrSSHFxPermissionDenied
}

func (h *sftpHandler) Filewrite(r *sftp.Request) (io.WriterAt, error) {
	if err := h.srv.backup.Allowed(h.ip); err != nil {
		h.srv.events.Warn("sftp", "отказ в приёме от %s: %v", h.ip, err)
		return nil, sftp.ErrSSHFxPermissionDenied
	}
	return &upload{h: h, name: path.Base(r.Filepath)}, nil
}

func (h *sftpHandler) Filecmd(r *sftp.Request) error {
	switch r.Method {
	case "Setstat", "Mkdir":
		return nil
	}
	return sftp.ErrSSHFxPermissionDenied
}

func (h *sftpHandler) Filelist(r *sftp.Request) (sftp.ListerAt, error) {
	switch r.Method {
	case "List":
		return listerAt{}, nil
	case "Stat":
		if path.Clean("/"+r.Filepath) == "/" {
			return listerAt{dirInfo{}}, nil
		}
		return nil, os.ErrNotExist
	}
	return nil, sftp.ErrSSHFxOpUnsupported
}

// upload накапливает файл в памяти и при закрытии передаёт его в BackupManager.
type upload struct {
	h      *sftpHandler
	name   string
	mu     sync.Mutex
	buf    []byte
	closed bool
}

func (u *upload) WriteAt(p []byte, off int64) (int, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if off < 0 || off+int64(len(p)) > backup.MaxFileSize {
		return 0, errors.New("file too large")
	}
	end := int(off) + len(p)
	if len(u.buf) < end {
		u.buf = append(u.buf, make([]byte, end-len(u.buf))...)
	}
	copy(u.buf[off:], p)
	return len(p), nil
}

func (u *upload) Close() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.closed {
		return nil
	}
	u.closed = true
	if len(u.buf) == 0 {
		return nil
	}
	_, err := u.h.srv.backup.Receive(u.h.ip, "SFTP", u.name, u.buf)
	return err
}

type listerAt []os.FileInfo

func (l listerAt) ListAt(f []os.FileInfo, offset int64) (int, error) {
	if offset >= int64(len(l)) {
		return 0, io.EOF
	}
	n := copy(f, l[offset:])
	if n < len(f) {
		return n, io.EOF
	}
	return n, nil
}

type dirInfo struct{}

func (dirInfo) Name() string       { return "/" }
func (dirInfo) Size() int64        { return 0 }
func (dirInfo) Mode() os.FileMode  { return os.ModeDir | 0o755 }
func (dirInfo) ModTime() time.Time { return time.Now() }
func (dirInfo) IsDir() bool        { return true }
func (dirInfo) Sys() any           { return nil }
