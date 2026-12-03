package syslog

import (
	"strconv"
	"strings"
)

var severityNames = [...]string{"emerg", "alert", "crit", "err", "warning", "notice", "info", "debug"}

type Parsed struct {
	Facility *int
	Severity string
	Text     string
}

// Parse разбирает PRI-заголовок <N> (RFC 3164/5424). Если его нет —
// уровень определяется по ключевым словам (detectType из старого сервера).
func Parse(raw string) Parsed {
	text := strings.ToValidUTF8(raw, "?")
	text = strings.Trim(text, "\x00\r\n ")
	p := Parsed{Text: text}

	if strings.HasPrefix(text, "<") {
		if end := strings.IndexByte(text, '>'); end > 1 && end <= 4 {
			if pri, err := strconv.Atoi(text[1:end]); err == nil && pri >= 0 && pri <= 191 {
				f := pri / 8
				p.Facility = &f
				p.Severity = severityNames[pri%8]
				p.Text = strings.TrimSpace(text[end+1:])
				return p
			}
		}
	}
	p.Severity = severityFromText(text)
	return p
}

// detectType — классификатор из старого Syslog Server.
func detectType(message string) string {
	msg := strings.ToLower(message)
	switch {
	case strings.Contains(msg, "critical"),
		strings.Contains(msg, "panic"),
		strings.Contains(msg, "emergency"),
		strings.Contains(msg, "crit:"):
		return "CRITICAL"
	case strings.Contains(msg, "link down"),
		strings.Contains(msg, "changed state to down"):
		return "LINK_DOWN"
	case strings.Contains(msg, "link up"),
		strings.Contains(msg, "changed state to up"):
		return "LINK_UP"
	case strings.Contains(msg, "error"),
		strings.Contains(msg, "failed"),
		strings.Contains(msg, "failure"):
		return "ERROR"
	case strings.Contains(msg, "warning"),
		strings.Contains(msg, "warn"):
		return "WARNING"
	default:
		return "INFO"
	}
}

func severityFromText(text string) string {
	switch detectType(text) {
	case "CRITICAL":
		return "crit"
	case "ERROR":
		return "err"
	case "WARNING":
		return "warning"
	case "LINK_DOWN", "LINK_UP":
		return "notice"
	default:
		return "info"
	}
}
