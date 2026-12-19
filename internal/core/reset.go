package core

import "regexp"

var resetBanner = regexp.MustCompile(`^rst:0x([0-9A-Fa-f]+)(?:\s*\(([^)]{1,40})\))?`)

func ResetReason(line string) (string, bool) {
	m := resetBanner.FindStringSubmatch(line)
	if m == nil {
		return "", false
	}
	if len(m) >= 3 && m[2] != "" {
		ok := true
		for _, r := range m[2] {
			if !((r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_') {
				ok = false
				break
			}
		}
		if ok {
			return m[2], true
		}
	}
	return "code 0x" + m[1], true
}
