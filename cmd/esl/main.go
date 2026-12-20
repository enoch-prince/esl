package main

import (
	"embed"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"embeddedseriallogger/internal/core"
	"github.com/wailsapp/wails/v3/pkg/application"
	"go.bug.st/serial"
	"go.bug.st/serial/enumerator"
)

//go:embed frontend/*
var frontendEmbed embed.FS

type identity struct{ VID, PID, Serial string }

func main() { os.Exit(run()) }

func run() int {
	exe, _ := os.Executable()
	fs := flag.NewFlagSet("esl", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	cli := fs.Bool("cli", false, "headless logging mode")
	list := fs.Bool("list", false, "list ports")
	config := fs.String("config", "", "settings file")
	portName := fs.String("port", "", "port name")
	match := fs.String("match", "", "device identity VID:PID[:serial]")
	baud := fs.Int("baud", 0, "baud rate")
	framing := fs.String("framing", "", "framing, for example 8N1")
	openPolicy := fs.String("open-policy", "", "hold-low, reset or assert-both")
	reconnect := fs.Bool("reconnect", true, "follow the device")
	resume := fs.String("resume", "", "manual, re-enumeration or probe")
	logEnabled := fs.Bool("log", true, "write text log")
	out := fs.String("out", "", "log folder")
	name := fs.String("name", "", "filename template")
	label := fs.String("label", "", "label token")
	ifExists := fs.String("if-exists", "", "suffix or append")
	rotate := fs.Int("rotate", 0, "rotate size in MB")
	rotateDaily := fs.Bool("rotate-daily", false, "rotate daily")
	newOnReset := fs.Bool("new-file-on-reset", false, "new file on reset")
	utc := fs.Bool("utc", false, "UTC timestamps")
	keepANSI := fs.Bool("keep-ansi", false, "keep ANSI sequences")
	syncMS := fs.Int("sync-ms", 0, "sync interval")
	quiet := fs.Bool("quiet", false, "file only")
	portType := fs.String("type", "", "auto, native or converter")
	resetLine := fs.String("reset-line", "", "rts or dtr")
	spoolMB := fs.Int("spool-mb", 0, "spool limit")
	raw := fs.Bool("raw", false, "raw .bin capture")
	if err := fs.Parse(os.Args[1:]); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if *list {
		return listPorts()
	}
	if !*cli {
		return desktop()
	}

	settingsPath := *config
	if settingsPath == "" {
		settingsPath = filepath.Join(filepath.Dir(exe), "esl.json")
	}
	settings, loadErr := core.LoadSettings(settingsPath)
	if loadErr != nil {
		if parseErr := core.RecoverCorruptSettings(settingsPath); parseErr == nil {
			fmt.Fprintln(os.Stderr, "esl.json corrupt; renamed and defaults loaded")
		}
		settings = core.DefaultSettings()
	} else if len(settings.Notices) > 0 {
		fmt.Fprintln(os.Stderr, strings.Join(settings.Notices, "; "))
	}
	settings = applyFlags(settings, options{portName, match, baud, framing, openPolicy, reconnect, resume, logEnabled, out, name, label, ifExists, rotate, rotateDaily, newOnReset, utc, keepANSI, syncMS, quiet, portType, resetLine, spoolMB, raw})

	folder := core.ResolvePortableFolder(exe, settings.Log.Folder)
	if err := os.MkdirAll(folder, 0755); err != nil {
		fmt.Fprintln(os.Stderr, "log folder cannot be written:", err)
		return 3
	}
	test := filepath.Join(folder, ".esl-write-test")
	f, err := os.OpenFile(test, os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		fmt.Fprintln(os.Stderr, "log folder cannot be written:", err)
		return 3
	}
	_ = f.Close()
	_ = os.Remove(test)

	var selected identity
	portCandidates := findMatchingPorts(*match, *portName)
	if len(portCandidates) == 0 && *portName == "" && *match == "" {
		fmt.Fprintln(os.Stderr, "no serial port specified")
		return 1
	}
	if len(portCandidates) > 1 && *match != "" {
		fmt.Fprintln(os.Stderr, "ambiguous match:")
		for _, p := range portCandidates {
			fmt.Fprintf(os.Stderr, "  %s %s:%s %s\n", p.Name, p.VID, p.PID, p.SerialNumber)
		}
		return 1
	}
	nameToOpen := ""
	if *portName != " " && *portName != "" {
		nameToOpen = *portName
	}
	if len(portCandidates) == 1 {
		nameToOpen = portCandidates[0].Name
		selected = identity{portCandidates[0].VID, portCandidates[0].PID, portCandidates[0].SerialNumber}
	}

	mode := serial.Mode{BaudRate: int(settings.Serial.Baud), DataBits: settings.Serial.DataBits, Parity: NoParity(settings.Serial.Parity), StopBits: StopBitsValue(settings.Serial.StopBits), InitialStatusBits: &serial.ModemOutputBits{}}
	var port serial.Port
	for port == nil {
		if nameToOpen == "" && *match == "" {
			time.Sleep(250 * time.Millisecond)
			continue
		}
		if nameToOpen == "" {
			p := matchOne(*match)
			if p != nil {
				if p.SerialNumber != "" || strings.Count(*match, ":") >= 2 {
					nameToOpen = p.Name
				} else {
					time.Sleep(250 * time.Millisecond)
					continue
				}
			}
		}
		if nameToOpen == "" {
			time.Sleep(250 * time.Millisecond)
			continue
		}
		var err error
		port, err = serial.Open(nameToOpen, &mode)
		if err != nil {
			fmt.Fprintf(os.Stderr, "port busy or open error: %v\n", err)
			time.Sleep(time.Second)
		}
	}
	defer port.Close()
	_ = port.SetReadTimeout(100 * time.Millisecond)

	logger, err := core.OpenLogger(folder, settings.Log.Template, settings.Log.Label, nameToOpen, selected.VID+":"+selected.PID, int(settings.Serial.Baud), settings.Log.Raw, settings.Log.UTC)
	if err != nil {
		fmt.Fprintln(os.Stderr, "cannot open log:", err)
		return 3
	}
	defer logger.Close()
	_ = logger.Marker("connected " + nameToOpen)
	fmt.Fprintf(os.Stderr, "Connected %s at %d baud\n", nameToOpen, settings.Serial.Baud)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	go func() { <-stop; close(done) }()

	assembler := core.Assembler{}
	bytesRead, bytesDropped := uint64(0), uint64(0)
	lines := 0
	buf := make([]byte, 4096)
	for {
		select {
		case <-done:
			if line := assembler.PartialFlush(time.Now()); line != nil {
				_ = logger.WriteLine(line.Kind, line.Text, line.Raw)
			}
			_ = logger.Sync()
			_ = logger.Marker("logging stopped")
			fmt.Printf("bytesRead=%d bytesDropped=%d linesRead=%d log=%s\n", bytesRead, bytesDropped, lines, logger.Name())
			return 0
		default:
		}
		n, err := port.Read(buf)
		if n > 0 {
			bytesRead += uint64(n)
			for _, line := range assembler.Feed(buf[:n], time.Now()) {
				lines++
				if reason, ok := core.ResetReason(line.Text); ok {
					fmt.Fprintln(os.Stderr, "reset detected:", reason)
					_ = logger.Marker("reset detected: " + reason)
				}
				if err := logger.WriteLine(line.Kind, line.Text, line.Raw); err != nil {
					fmt.Fprintln(os.Stderr, "logger error:", err)
				}
				if !*quiet {
					fmt.Print(line.Text + "\n")
				}
			}
		}
		if err != nil && n == 0 {
			fmt.Fprintln(os.Stderr, "read error:", err)
			_ = logger.Marker("disconnected (read error)")
			if settings.Reconnect.Enabled {
				_ = port.Close()
				port = nil
				for {
					select {
					case <-done:
						return 0
					default:
					}
					if p := matchOne(*match); p != nil {
						nameToOpen = p.Name
					}
					ports := findMatchingPorts(*match, nameToOpen)
					if len(ports) == 1 {
						reopened, openErr := serial.Open(ports[0].Name, &mode)
						if openErr == nil {
							port = reopened
							nameToOpen = ports[0].Name
							_ = port.SetReadTimeout(100 * time.Millisecond)
							_ = logger.Marker("reconnected " + nameToOpen)
							fmt.Fprintln(os.Stderr, "Reconnected", nameToOpen)
							break
						}
					}
					time.Sleep(250 * time.Millisecond)
				}
			} else {
				fmt.Printf("bytesRead=%d bytesDropped=%d linesRead=%d log=%s\n", bytesRead, bytesDropped, lines, logger.Name())
				return 0
			}
		}
	}
}

type options struct {
	portName, match                        *string
	baud                                   *int
	framing, openPolicy                    *string
	reconnect                              *bool
	resume                                 *string
	logEnabled                             *bool
	out, name, label, ifExists             *string
	rotate                                 *int
	rotateDaily, newOnReset, utc, keepANSI *bool
	syncMS                                 *int
	quiet                                  *bool
	portType, resetLine                    *string
	spoolMB                                *int
	raw                                    *bool
}

func applyFlags(s core.Settings, o options) core.Settings {
	if *o.baud != 0 {
		s.Serial.Baud = uint(*o.baud)
	}
	if *o.out != "" {
		s.Log.Folder = *o.out
	}
	if *o.name != "" {
		s.Log.Template = *o.name
	}
	if *o.label != "" {
		s.Log.Label = *o.label
	}
	if *o.ifExists != "" {
		s.Log.IfExists = *o.ifExists
	}
	if *o.rotate != 0 {
		s.Log.RotateMB = *o.rotate
	}
	if *o.rotateDaily {
		s.Log.RotateDaily = true
	}
	if *o.newOnReset {
		s.Log.NewFileOnReset = true
	}
	if *o.utc {
		s.Log.UTC = true
	}
	if *o.keepANSI {
		s.Log.StripANSI = false
	}
	if *o.syncMS != 0 {
		s.Log.SyncMS = *o.syncMS
	}
	if *o.portType != "" {
		s.Serial.Type = *o.portType
	}
	if *o.resetLine != "" {
		s.Serial.ResetLine = *o.resetLine
	}
	if *o.spoolMB != 0 {
		s.Log.SpoolMB = *o.spoolMB
	}
	if *o.raw {
		s.Log.Raw = true
	}
	s.Reconnect.Enabled = *o.reconnect
	s.Log.Enabled = *o.logEnabled
	if *o.openPolicy != "" {
		s.Serial.OpenPolicy = *o.openPolicy
	}
	if *o.resume != "" {
		s.Reconnect.Resume = *o.resume
	}
	if *o.framing != "" {
		parseFraming(*o.framing, &s)
	}
	return s
}

func parseFraming(v string, s *core.Settings) {
	if len(v) >= 3 {
		var db int
		_, _ = fmt.Sscanf(v[:1], "%d", &db)
		if db >= 5 && db <= 8 {
			s.Serial.DataBits = db
		}
		s.Serial.Parity = strings.ToLower(v[1:2])
		s.Serial.StopBits = 1
		if len(v) > 2 && v[2:] == "2" {
			s.Serial.StopBits = 2
		}
	}
}
func NoParity(v string) serial.Parity {
	switch v {
	case "even":
		return serial.EvenParity
	case "odd":
		return serial.OddParity
	case "mark":
		return serial.MarkParity
	case "space":
		return serial.SpaceParity
	}
	return serial.NoParity
}
func StopBitsValue(v int) serial.StopBits {
	if v == 2 {
		return serial.TwoStopBits
	}
	if v == 15 || v == 0 {
		return serial.OnePointFiveStopBits
	}
	return serial.OneStopBit
}

func listPorts() int {
	ports, err := enumerator.GetDetailedPortsList(enumerator.All)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	for _, p := range ports {
		fmt.Printf("%s\t%s:%s\t%s\n", p.Name, p.VID, p.PID, p.SerialNumber)
	}
	return 0
}
func findMatchingPorts(match, portName string) []*enumerator.PortDetails {
	ports, _ := enumerator.GetDetailedPortsList(enumerator.All)
	if portName != " " && portName != "" {
		for _, p := range ports {
			if p.Name == portName {
				return []*enumerator.PortDetails{p}
			}
		}
	}
	if match == "" {
		return ports
	}
	var out []*enumerator.PortDetails
	parts := strings.Split(match, ":")
	for _, p := range ports {
		if len(parts) >= 2 && strings.EqualFold(p.VID, parts[0]) && strings.EqualFold(p.PID, parts[1]) {
			if len(parts) == 3 && p.SerialNumber != "" && !strings.EqualFold(p.SerialNumber, parts[2]) {
				continue
			}
			out = append(out, p)
		}
	}
	return out
}
func matchOne(match string) *enumerator.PortDetails {
	if match == "" {
		return nil
	}
	ports := findMatchingPorts(match, "")
	if len(ports) == 1 {
		return ports[0]
	}
	return nil
}
func cliNotice() string {
	return "headless mode"
}

func desktop() int {
	sub, err := fs.Sub(frontendEmbed, "frontend")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	executable, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, "could not locate executable:", err)
		return 1
	}
	app := application.New(application.Options{
		Name: "embedded-serial-logger",
		Assets: application.AssetOptions{
			Handler: desktopHandler(sub, newDesktopState(executable)),
		},
	})
	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "embedded-serial-logger",
		Width:     1000,
		Height:    680,
		MinWidth:  720,
		MinHeight: 480,
		URL:       "/",
	})
	if err := app.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}
