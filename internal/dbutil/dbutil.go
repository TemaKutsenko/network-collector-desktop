package dbutil

import "strings"

// LikeEscape экранирует спецсимволы LIKE (используется с ESCAPE '\').
func LikeEscape(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}
