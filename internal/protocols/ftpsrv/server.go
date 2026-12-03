package ftpsrv

import (
	"bufio"
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net"
	"strconv"
	"strings"
	"time"

	"network-collector/internal/backup"
	"network-collector/internal/devices"
	"network-collector/internal/events"
)

// Server — приёмный FTP-сервер (только загрузка файлов на сервер).
type Server struct {
	addr             string
	user, pass       string
	pasvMin, pasvMax int
	backup           *backup.Manager
	events           *events.Recorder
}

func NewServer(bind string, port int, user, pass string, pasvMin, pasvMax int,
	bm *backup.Manager, ev *events.Recorder) *Server {
	return &Server{
		addr: net.JoinHostPort(bind, fmt.Sprint(port)),
		user: user, pass: pass,
		pasvMin: pasvMin, pasvMax: pasvMax,
		backup: bm, events: ev,
	}
}

func (s *Server) Run(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.addr)
	if err != nil {
		return err
	}
	go func() {
		<-ctx.Done()
		ln.Close()
	}()
	s.events.Info("ftp", "слушает TCP %s", s.addr)
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return nil
			}
			time.Sleep(100 * time.Millisecond)
			continue
		}
		go s.serve(conn)
	}
}

func (s *Server) checkAuth(user, pass string) bool {
	if s.user == "" {
		return true
	}
	u := subtle.ConstantTimeCompare([]byte(user), []byte(s.user))
	p := subtle.ConstantTimeCompare([]byte(pass), []byte(s.pass))
	return u == 1 && p == 1
}

type session struct {
	srv      *Server
	conn     net.Conn
	rd       *bufio.Reader
	ip       string
	user     string
	authed   bool
	pasv     net.Listener
	activeTo string
}

func (s *Server) serve(conn net.Conn) {
	defer conn.Close()
	ip := ""
	if ta, ok := conn.RemoteAddr().(*net.TCPAddr); ok {
		ip = devices.NormalizeIP(ta.IP.String())
	}
	ss := &session{srv: s, conn: conn, rd: bufio.NewReader(conn), ip: ip}
	defer ss.closePasv()

	ss.reply(220, "Network Collector FTP ready")
	for {
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Minute))
		line, err := ss.rd.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		cmd, arg := line, ""
		if i := strings.IndexByte(line, ' '); i >= 0 {
			cmd, arg = line[:i], strings.TrimSpace(line[i+1:])
		}
		if !ss.dispatch(strings.ToUpper(cmd), arg) {
			return
		}
	}
}

func (ss *session) reply(code int, msg string) {
	_, _ = fmt.Fprintf(ss.conn, "%d %s\r\n", code, msg)
}

func (ss *session) dispatch(cmd, arg string) bool {
	switch cmd {
	case "USER":
		ss.user = arg
		ss.authed = false
		ss.reply(331, "Password required")
	case "PASS":
		if ss.srv.checkAuth(ss.user, arg) {
			ss.authed = true
			ss.reply(230, "Logged in")
		} else {
			ss.srv.events.Warn("ftp", "неверный логин/пароль от %s", ss.ip)
			ss.reply(530, "Login incorrect")
		}
	case "QUIT":
		ss.reply(221, "Goodbye")
		return false
	case "FEAT":
		_, _ = fmt.Fprint(ss.conn, "211-Features:\r\n EPSV\r\n UTF8\r\n211 End\r\n")
	case "OPTS", "NOOP", "TYPE", "MODE", "STRU":
		ss.reply(200, "OK")
	case "SYST":
		ss.reply(215, "UNIX Type: L8")
	default:
		if !ss.authed {
			ss.reply(530, "Please login with USER and PASS")
			return true
		}
		ss.dispatchAuthed(cmd, arg)
	}
	return true
}

func (ss *session) dispatchAuthed(cmd, arg string) {
	switch cmd {
	case "PWD", "XPWD":
		ss.reply(257, `"/" is the current directory`)
	case "CWD", "XCWD", "CDUP", "XCUP":
		ss.reply(250, "Directory changed")
	case "MKD", "XMKD":
		ss.reply(257, `"/" created`)
	case "PASV":
		ss.cmdPasv()
	case "EPSV":
		ss.cmdEpsv()
	case "PORT":
		ss.cmdPort(arg)
	case "EPRT":
		ss.cmdEprt(arg)
	case "STOR", "APPE", "STOU":
		ss.cmdStor(arg)
	case "LIST", "NLST", "MLSD":
		ss.cmdList()
	case "SIZE", "MDTM", "RETR", "DELE", "RMD", "XRMD", "RNFR", "RNTO":
		ss.reply(550, "Not available")
	case "ABOR":
		ss.reply(226, "OK")
	default:
		ss.reply(502, "Command not implemented")
	}
}

func (ss *session) closePasv() {
	if ss.pasv != nil {
		ss.pasv.Close()
		ss.pasv = nil
	}
}

func (ss *session) listenData() (*net.TCPAddr, error) {
	ss.closePasv()
	local, ok := ss.conn.LocalAddr().(*net.TCPAddr)
	if !ok {
		return nil, errors.New("no local address")
	}
	host := local.IP.String()
	lo, hi := ss.srv.pasvMin, ss.srv.pasvMax

	var ln net.Listener
	var err error
	if lo > 0 && hi >= lo {
		span := hi - lo + 1
		start := rand.Intn(span)
		for i := 0; i < span; i++ {
			port := lo + (start+i)%span
			ln, err = net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
			if err == nil {
				break
			}
		}
	} else {
		ln, err = net.Listen("tcp", net.JoinHostPort(host, "0"))
	}
	if err != nil {
		return nil, err
	}
	ss.pasv = ln
	ss.activeTo = ""
	return ln.Addr().(*net.TCPAddr), nil
}

func (ss *session) cmdPasv() {
	addr, err := ss.listenData()
	if err != nil {
		ss.reply(425, "Cannot open passive connection")
		return
	}
	ip4 := addr.IP.To4()
	if ip4 == nil {
		ss.closePasv()
		ss.reply(522, "Use EPSV")
		return
	}
	ss.reply(227, fmt.Sprintf("Entering Passive Mode (%d,%d,%d,%d,%d,%d)",
		ip4[0], ip4[1], ip4[2], ip4[3], addr.Port>>8, addr.Port&255))
}

func (ss *session) cmdEpsv() {
	addr, err := ss.listenData()
	if err != nil {
		ss.reply(425, "Cannot open passive connection")
		return
	}
	ss.reply(229, fmt.Sprintf("Entering Extended Passive Mode (|||%d|)", addr.Port))
}

func (ss *session) setActive(host string, port int) {
	if devices.NormalizeIP(host) != ss.ip || port <= 0 || port > 65535 {
		ss.reply(501, "Address mismatch")
		return
	}
	ss.closePasv()
	ss.activeTo = net.JoinHostPort(host, strconv.Itoa(port))
	ss.reply(200, "PORT command successful")
}

func (ss *session) cmdPort(arg string) {
	parts := strings.Split(arg, ",")
	if len(parts) != 6 {
		ss.reply(501, "Syntax error")
		return
	}
	n := make([]int, 6)
	for i, p := range parts {
		v, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil || v < 0 || v > 255 {
			ss.reply(501, "Syntax error")
			return
		}
		n[i] = v
	}
	ss.setActive(fmt.Sprintf("%d.%d.%d.%d", n[0], n[1], n[2], n[3]), n[4]<<8|n[5])
}

func (ss *session) cmdEprt(arg string) {
	if len(arg) < 2 {
		ss.reply(501, "Syntax error")
		return
	}
	parts := strings.Split(arg, string(arg[0]))
	if len(parts) < 4 {
		ss.reply(501, "Syntax error")
		return
	}
	port, err := strconv.Atoi(parts[3])
	if err != nil {
		ss.reply(501, "Syntax error")
		return
	}
	ss.setActive(parts[2], port)
}

func (ss *session) openData() (net.Conn, error) {
	if ss.pasv != nil {
		ln := ss.pasv
		ss.pasv = nil
		defer ln.Close()
		if tl, ok := ln.(*net.TCPListener); ok {
			_ = tl.SetDeadline(time.Now().Add(30 * time.Second))
		}
		c, err := ln.Accept()
		if err != nil {
			return nil, err
		}
		if ta, ok := c.RemoteAddr().(*net.TCPAddr); ok && devices.NormalizeIP(ta.IP.String()) != ss.ip {
			c.Close()
			return nil, errors.New("data connection from unexpected address")
		}
		return c, nil
	}
	if ss.activeTo != "" {
		addr := ss.activeTo
		ss.activeTo = ""
		return net.DialTimeout("tcp", addr, 15*time.Second)
	}
	return nil, errors.New("no data connection (use PASV or PORT)")
}

func (ss *session) cmdList() {
	ss.reply(150, "Opening data connection")
	dc, err := ss.openData()
	if err != nil {
		ss.reply(425, "Cannot open data connection")
		return
	}
	dc.Close()
	ss.reply(226, "Directory is empty")
}

func (ss *session) cmdStor(name string) {
	if name == "" {
		ss.reply(501, "Filename required")
		return
	}
	if err := ss.srv.backup.Allowed(ss.ip); err != nil {
		ss.srv.events.Warn("ftp", "отказ в приёме от %s: %v", ss.ip, err)
		ss.closePasv()
		ss.reply(550, "Upload not permitted")
		return
	}
	ss.reply(150, "Ready to receive data")
	dc, err := ss.openData()
	if err != nil {
		ss.reply(425, "Cannot open data connection")
		return
	}
	_ = dc.SetDeadline(time.Now().Add(15 * time.Minute))
	data, err := io.ReadAll(io.LimitReader(dc, backup.MaxFileSize+1))
	dc.Close()
	if err != nil {
		ss.reply(426, "Transfer aborted")
		return
	}
	if len(data) > backup.MaxFileSize {
		ss.reply(552, "File too large")
		return
	}
	if _, err := ss.srv.backup.Receive(ss.ip, "FTP", name, data); err != nil {
		ss.reply(451, "Cannot store file")
		return
	}
	ss.reply(226, "Transfer complete")
}
