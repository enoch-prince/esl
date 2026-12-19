package core

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type Logger struct {
	mu                sync.Mutex
	file, raw         *os.File
	TextPath, RawPath string
	Raw, UTC          bool
}

func OpenLogger(folder, template, label, port, vidpid string, baud int, raw, utc bool) (*Logger, error) {
	if err := os.MkdirAll(folder, 0755); err != nil {
		return nil, err
	}
	now := time.Now()
	ctx := NameContext{Label: label, Port: port, VIDPID: vidpid, Baud: baud, Date: now.Format("2006-01-02"), Time: now.Format("150405"), SessionNumber: 1}
	text, bin, err := NextFile(folder, template, ctx, raw)
	if err != nil {
		return nil, err
	}
	l := &Logger{TextPath: text, RawPath: bin, Raw: raw, UTC: utc}
	tf, err := os.OpenFile(text, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return nil, err
	}
	l.file = tf
	if raw {
		rf, err := os.OpenFile(bin, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
		if err != nil {
			_ = tf.Close()
			l.file = nil
			return nil, err
		}
		l.raw = rf
	}
	header := fmt.Sprintf("# esl 1.0.0\n# started %s\n", l.Timestamp(now))
	if _, err := l.file.WriteString(header); err != nil {
		return nil, err
	}
	return l, nil
}
func (l *Logger) Timestamp(t time.Time) string {
	if l.UTC {
		return t.UTC().Format("2006-01-02T15:04:05.000Z")
	}
	_, off := t.Zone()
	sign := "+"
	if off < 0 {
		sign = "-"
		off = -off
	}
	return fmt.Sprintf("%s %s%02d:%02d", t.Local().Format("2006-01-02 15:04:05.000"), sign, off/3600, (off%3600)/60)
}
func (l *Logger) WriteLine(kind byte, text string, raw []byte) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return fmt.Errorf("logger is closed")
	}
	t := time.Now()
	prefix := kind
	line := fmt.Sprintf("%s %c %s\n", l.Timestamp(t), prefix, text)
	if _, err := l.file.WriteString(line); err != nil {
		return err
	}
	if (prefix == '|' || prefix == '+') && l.raw != nil {
		if _, err := l.raw.Write(raw); err != nil {
			return err
		}
	}
	return nil
}
func (l *Logger) Marker(text string) error { return l.WriteLine('#', text, nil) }
func (l *Logger) Sync() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.raw != nil {
		if err := l.raw.Sync(); err != nil {
			return err
		}
	}
	if l.file != nil {
		return l.file.Sync()
	}
	return nil
}
func (l *Logger) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	var first error
	if l.raw != nil {
		if err := l.raw.Close(); err != nil && first == nil {
			first = err
		}
		l.raw = nil
	}
	if l.file != nil {
		if err := l.file.Close(); err != nil && first == nil {
			first = err
		}
		l.file = nil
	}
	return first
}
func (l *Logger) Name() string { return filepath.Base(l.TextPath) }
