package sshsrv

import (
	"bufio"
	"io"
	"strconv"
	"strings"

	"golang.org/x/crypto/ssh"

	"network-collector/internal/backup"
)

// serveSCP реализует приёмную сторону SCP (scp -t): принимает файлы, присланные устройством.
func (s *Server) serveSCP(ch ssh.Channel, ip string) {
	defer ch.Close()
	status := uint32(0)
	defer func() {
		_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{status}))
	}()

	ack := func() { _, _ = ch.Write([]byte{0}) }
	fail := func(msg string) {
		status = 1
		_, _ = ch.Write(append([]byte{2}, []byte(msg+"\n")...))
	}

	ack()
	rd := bufio.NewReader(ch)
	for {
		line, err := rd.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			continue
		}
		switch line[0] {
		case 'T', 'D', 'E':
			ack()
		case 'C':
			f := strings.SplitN(line[1:], " ", 3)
			if len(f) != 3 {
				fail("bad C line")
				return
			}
			size, err := strconv.ParseInt(f[1], 10, 64)
			if err != nil || size < 0 || size > backup.MaxFileSize {
				fail("bad file size")
				return
			}
			if err := s.backup.Allowed(ip); err != nil {
				s.events.Warn("scp", "отказ в приёме от %s: %v", ip, err)
				fail("upload not permitted")
				return
			}
			ack()
			data := make([]byte, size)
			if _, err := io.ReadFull(rd, data); err != nil {
				return
			}
			if _, err := rd.ReadByte(); err != nil {
				return
			}
			if _, err := s.backup.Receive(ip, "SCP", f[2], data); err != nil {
				fail("cannot store file")
				return
			}
			ack()
		default:
			fail("unsupported scp command")
			return
		}
	}
}
