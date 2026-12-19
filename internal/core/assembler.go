package core

import (
	"bytes"
	"encoding/hex"
	"regexp"
	"time"
)

type Line struct {
	Text      string
	Raw       []byte
	Timestamp time.Time
	Kind      byte
}

type Assembler struct {
	buf       []byte
	started   bool
	first     time.Time
	pendingCR bool
}

func (a *Assembler) Feed(p []byte, now time.Time) []Line {
	result := make([]Line, 0)
	for _, b := range p {
		if a.pendingCR {
			a.pendingCR = false
			if b == '\n' {
				result = append(result, a.finish())
				continue
			}
			result = append(result, a.finish())
		}
		if b == '\r' {
			a.pendingCR = true
			if !a.started {
				a.started = true
				a.first = now
			}
			continue
		}
		if b == '\n' {
			result = append(result, a.finish())
			continue
		}
		if !a.started {
			a.started = true
			a.first = now
		}
		a.buf = append(a.buf, b)
		if len(a.buf) >= 4096 {
			result = append(result, a.flush())
		}
	}
	return result
}
func (a *Assembler) finish() Line {
	raw := append([]byte(nil), a.buf...)
	line := Line{Text: escapeText(raw), Raw: raw, Timestamp: a.first, Kind: '|'}
	a.buf = nil
	a.started = false
	a.first = time.Time{}
	a.pendingCR = false
	return line
}
func (a *Assembler) flush() Line {
	raw := append([]byte(nil), a.buf...)
	a.buf = nil
	line := Line{Text: escapeText(raw), Raw: raw, Timestamp: a.first, Kind: '|'}
	a.started = false
	a.first = time.Time{}
	return line
}
func (a *Assembler) PartialFlush(now time.Time) *Line {
	if !a.started || len(a.buf) == 0 {
		return nil
	}
	line := a.flush()
	return &line
}

var csiPattern = regexp.MustCompile(`\x1b\[[0-?]*[ -\/]*[@-~]`)

func stripANSI(p []byte) []byte { return csiPattern.ReplaceAll(p, nil) }

func escapeText(p []byte) string {
	p = stripANSI(p)
	var out bytes.Buffer
	for len(p) > 0 {
		r, size := validRune(p)
		if r == rune(0xfffd) && size == 1 {
			out.WriteString("\\x")
			out.WriteString(hex.EncodeToString([]byte{p[0]})[:2])
		} else if r == '\\' {
			out.WriteString("\\\\")
		} else if r == '\t' {
			out.WriteRune(r)
		} else if r < 0x20 || r == 0x7f {
			out.WriteString("\\x")
			h := hex.EncodeToString([]byte{byte(r)})
			out.WriteString(h)
		} else {
			out.WriteRune(r)
		}
		p = p[size:]
	}
	s := out.String()
	b := []byte(s)
	for i := 0; i+3 < len(b); i++ {
		if b[i] == '\\' && b[i+1] == 'x' && b[i+2] >= 'a' && b[i+2] <= 'f' {
			b[i+2] -= 32
		}
		if b[i] == '\\' && b[i+1] == 'x' && b[i+3] >= 'a' && b[i+3] <= 'f' {
			b[i+3] -= 32
		}
	}
	return string(b)
}
func validRune(p []byte) (rune, int) {
	b0 := p[0]
	if b0 < 0x80 {
		return rune(b0), 1
	}
	if b0 >= 0xc2 && b0 <= 0xdf && len(p) >= 2 && p[1] >= 0x80 && p[1] <= 0xbf {
		return rune(b0&31)<<6 | rune(p[1]&63), 2
	}
	if b0 >= 0xe0 && b0 <= 0xef && len(p) >= 3 && p[1] >= 0x80 && p[1] <= 0xbf && p[2] >= 0x80 && p[2] <= 0xbf && !(b0 == 0xe0 && p[1] < 0xa0) {
		return rune(b0&15)<<12 | rune(p[1]&63)<<6 | rune(p[2]&63), 3
	}
	if b0 >= 0xf0 && b0 <= 0xf4 && len(p) >= 4 && p[1] >= 0x80 && p[1] <= 0xbf && p[2] >= 0x80 && p[2] <= 0xbf && p[3] >= 0x80 && p[3] <= 0xbf && !(b0 == 0xf0 && p[1] < 0x90) && !(b0 == 0xf4 && p[1] > 0x8f) {
		return rune(b0&7)<<18 | rune(p[1]&63)<<12 | rune(p[2]&63)<<6 | rune(p[3]&63), 4
	}
	return rune(0xfffd), 1
}
