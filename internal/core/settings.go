package core

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type SerialSettings struct {
	Baud       uint   `json:"baud"`
	DataBits   int    `json:"dataBits"`
	Parity     string `json:"parity"`
	StopBits   int    `json:"stopBits"`
	OpenPolicy string `json:"openPolicy"`
	ResetLine  string `json:"resetLine"`
	Type       string `json:"type"`
}
type ReconnectSettings struct {
	Enabled       bool   `json:"enabled"`
	PollMS        int    `json:"pollMs"`
	ProbeGraceSec int    `json:"probeGraceSec"`
	Resume        string `json:"resume"`
}
type LogSettings struct {
	Enabled        bool   `json:"enabled"`
	Folder         string `json:"folder"`
	Template       string `json:"template"`
	Label          string `json:"label"`
	IfExists       string `json:"ifExists"`
	RotateMB       int    `json:"rotateMB"`
	RotateDaily    bool   `json:"rotateDaily"`
	NewFileOnReset bool   `json:"newFileOnReset"`
	StripANSI      bool   `json:"stripAnsi"`
	UTC            bool   `json:"utc"`
	SyncMS         int    `json:"syncMs"`
	SpoolMB        int    `json:"spoolMB"`
	Raw            bool   `json:"raw"`
}
type Settings struct {
	Version   int               `json:"version"`
	Serial    SerialSettings    `json:"serial"`
	Reconnect ReconnectSettings `json:"reconnect"`
	Log       LogSettings       `json:"log"`
	Notices   []string          `json:"-"`
}

func DefaultSettings() Settings {
	return Settings{Version: 1,
		Serial:    SerialSettings{Baud: 115200, DataBits: 8, Parity: "none", StopBits: 1, OpenPolicy: "hold-low", ResetLine: "rts", Type: "auto"},
		Reconnect: ReconnectSettings{Enabled: true, PollMS: 250, ProbeGraceSec: 15, Resume: "auto"},
		Log:       LogSettings{Enabled: true, Folder: "logs", Template: "{label}_{date}_{time}.log", Label: "esp32", IfExists: "suffix", RotateMB: 50, StripANSI: true, SyncMS: 1000, SpoolMB: 64}}
}

func LoadSettings(path string) (Settings, error) {
	s := DefaultSettings()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return s, fmt.Errorf("parse settings: %w", err)
	}
	if s.Serial.Baud < 50 || s.Serial.Baud > 4000000 {
		s.Serial.Baud = 115200
		s.Notices = append(s.Notices, "serial.baud reset to default")
	}
	if s.Serial.DataBits < 5 || s.Serial.DataBits > 8 {
		s.Serial.DataBits = 8
		s.Notices = append(s.Notices, "serial.dataBits reset to default")
	}
	if s.Log.RotateMB < 1 || s.Log.RotateMB > 4096 {
		s.Log.RotateMB = 50
		s.Notices = append(s.Notices, "log.rotateMB reset to default")
	}
	if s.Log.SyncMS < 250 || s.Log.SyncMS > 10000 {
		s.Log.SyncMS = 1000
		s.Notices = append(s.Notices, "log.syncMs reset to default")
	}
	if s.Log.SpoolMB < 8 || s.Log.SpoolMB > 1024 {
		s.Log.SpoolMB = 64
		s.Notices = append(s.Notices, "log.spoolMB reset to default")
	}
	s.Version = 1
	return s, nil
}

func SaveSettings(path string, s Settings) error {
	s.Version = 1
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0600); err != nil {
		return err
	}
	f, err := os.Open(tmp)
	if err == nil {
		_ = f.Sync()
		_ = f.Close()
	}
	return os.Rename(tmp, path)
}
func RecoverCorruptSettings(path string) error {
	_, err := os.Stat(path)
	if err != nil {
		return err
	}
	return os.Rename(path, fmt.Sprintf("%s.bad-%s", path, time.Now().Format("20060102-150405")))
}
func ResolvePortableFolder(executable, configured string) string {
	if filepath.IsAbs(configured) {
		return filepath.Clean(configured)
	}
	return filepath.Join(filepath.Dir(executable), filepath.Clean(configured))
}
