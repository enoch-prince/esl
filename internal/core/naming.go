package core

import (
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

type NameContext struct {
	Label, Port, VIDPID, Date, Time, Template string
	Baud, SessionNumber                       int
}

func ExpandTemplate(template string, ctx NameContext) string {
	repl := strings.NewReplacer("{label}", ctx.Label, "{date}", ctx.Date, "{time}", ctx.Time, "{port}", ctx.Port,
		"{baud}", itoa(ctx.Baud), "{vidpid}", ctx.VIDPID, "{n}", itoa(ctx.SessionNumber))
	return repl.Replace(template)
}
func itoa(v int) string {
	if v == 0 {
		return ""
	}
	var b strings.Builder
	for v > 0 {
		b.WriteByte(byte('0' + v%10))
		v /= 10
	}
	s := b.String()
	r := []rune(s)
	for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
		r[i], r[j] = r[j], r[i]
	}
	return string(r)
}

func NormalizeName(name string) string {
	name = strings.Map(func(r rune) rune {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|':
			return '_'
		default:
			if unicode.IsControl(r) {
				return '_'
			}
			return r
		}
	}, name)
	name = strings.TrimRight(name, ". ")
	if name == "" {
		name = "esl"
	}
	upper := strings.ToUpper(name)
	if upper == "CON" || upper == "PRN" || upper == "AUX" || upper == "NUL" || (len(upper) == 4 &&
		(strings.HasPrefix(upper, "COM") || strings.HasPrefix(upper, "LPT")) && upper[3] >= '1' && upper[3] <= '9') {
		name = "_" + name
	}
	lower := strings.ToLower(name)
	base := name
	if strings.HasSuffix(lower, ".log") || strings.HasSuffix(lower, ".txt") {
		base = name[:len(name)-4]
	}
	r := []rune(base)
	if len(r) > 120 {
		r = r[:120]
	}
	base = strings.TrimRight(string(r), ". ")
	if base == "" {
		base = "esl"
	}
	return base + ".log"
}
func NextFile(folder, template string, ctx NameContext, raw bool) (string, string, error) {
	if err := os.MkdirAll(folder, 0755); err != nil {
		return "", "", err
	}
	base := strings.TrimSuffix(NormalizeName(ExpandTemplate(template, ctx)), ".log")
	candidate := base
	for i := 0; ; i++ {
		text := filepath.Join(folder, candidate+".log")
		bin := filepath.Join(folder, candidate+".bin")
		if exists(text) == false && (raw == false || exists(bin) == false) {
			return text, bin, nil
		}
		candidate = base + "_" + itoa(i+1)
	}
}
func exists(p string) bool { _, err := os.Lstat(p); return err == nil }
