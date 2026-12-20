package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"embeddedseriallogger/internal/core"
	"go.bug.st/serial"
	"go.bug.st/serial/enumerator"
)

type desktopEvent struct {
	ID        uint64 `json:"id"`
	Text      string `json:"text"`
	Timestamp string `json:"timestamp"`
	Hex       string `json:"hex"`
}

type desktopState struct {
	mu             sync.Mutex
	openPort       func(string, *serial.Mode) (serial.Port, error)
	listPorts      func() ([]*enumerator.PortDetails, error)
	port           serial.Port
	generation     uint64
	device         identity
	status         string
	message        string
	portName       string
	baud           int
	openPolicy     string
	resetLine      string
	dtr            bool
	rts            bool
	autoReconnect  bool
	bytesRead      uint64
	linesRead      uint64
	resets         uint64
	startedAt      time.Time
	events         []desktopEvent
	nextEventID    uint64
	loggingEnabled bool
	loggerStatus   string
	logger         *core.Logger
	logFolder      string
	logSettings    core.LogSettings
	settings       core.Settings
	settingsPath   string
}

func newDesktopState(executable string) *desktopState {
	settingsPath := filepath.Join(filepath.Dir(executable), "esl.json")
	settings, err := core.LoadSettings(settingsPath)
	message := "Select a port and baud rate, then connect."
	if err != nil {
		if strings.HasPrefix(err.Error(), "parse settings:") && core.RecoverCorruptSettings(settingsPath) == nil {
			message = "Settings were invalid and have been backed up; defaults are in use."
		} else {
			message = "Settings could not be loaded; defaults are in use: " + err.Error()
		}
		settings = core.DefaultSettings()
	} else if len(settings.Notices) > 0 {
		message = strings.Join(settings.Notices, "; ")
	}
	return &desktopState{
		openPort:       serial.Open,
		listPorts:      func() ([]*enumerator.PortDetails, error) { return enumerator.GetDetailedPortsList(enumerator.All) },
		status:         "Idle",
		message:        message,
		openPolicy:     settings.Serial.OpenPolicy,
		resetLine:      settings.Serial.ResetLine,
		baud:           int(settings.Serial.Baud),
		autoReconnect:  settings.Reconnect.Enabled,
		loggingEnabled: settings.Log.Enabled,
		loggerStatus:   "On (starts when connected)",
		logFolder:      core.ResolvePortableFolder(executable, settings.Log.Folder),
		logSettings:    settings.Log,
		settings:       settings,
		settingsPath:   settingsPath,
	}
}

func desktopHandler(assets fs.FS, state *desktopState) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/ports", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeAPIError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		ports, err := state.listPorts()
		if err != nil {
			writeAPIError(w, http.StatusInternalServerError, "could not enumerate serial ports: "+err.Error())
			return
		}
		result := make([]map[string]string, 0, len(ports))
		for _, port := range ports {
			result = append(result, map[string]string{
				"name":         port.Name,
				"vid":          port.VID,
				"pid":          port.PID,
				"serialNumber": port.SerialNumber,
				"product":      port.Product,
			})
		}
		writeJSON(w, http.StatusOK, map[string]any{"ports": result})
	})
	mux.HandleFunc("/api/state", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeAPIError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		after, err := strconv.ParseUint(r.URL.Query().Get("after"), 10, 64)
		if err != nil && r.URL.Query().Get("after") != "" {
			writeAPIError(w, http.StatusBadRequest, "invalid event cursor")
			return
		}
		writeJSON(w, http.StatusOK, state.snapshot(after))
	})
	mux.HandleFunc("/api/connect", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeAPIError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var request struct {
			Port       string `json:"port"`
			Baud       int    `json:"baud"`
			OpenPolicy string `json:"openPolicy"`
			ResetLine  string `json:"resetLine"`
		}
		if err := decodeRequest(w, r, &request); err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := state.connect(request.Port, request.Baud, request.OpenPolicy, request.ResetLine); err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, state.snapshot(0))
	})
	mux.HandleFunc("/api/disconnect", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeAPIError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		if err := state.disconnect("Idle", "Disconnected by user."); err != nil {
			writeAPIError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, state.snapshot(0))
	})
	mux.HandleFunc("/api/send", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeAPIError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var request struct {
			Text   string `json:"text"`
			Ending string `json:"ending"`
		}
		if err := decodeRequest(w, r, &request); err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := state.send(request.Text, request.Ending); err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, state.snapshot(0))
	})
	mux.HandleFunc("/api/action", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeAPIError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var request struct {
			Action string `json:"action"`
		}
		if err := decodeRequest(w, r, &request); err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := state.action(request.Action); err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, state.snapshot(0))
	})
	mux.HandleFunc("/api/line", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeAPIError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var request struct {
			Line  string `json:"line"`
			Value bool   `json:"value"`
		}
		if err := decodeRequest(w, r, &request); err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := state.setLine(request.Line, request.Value); err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, state.snapshot(0))
	})
	mux.HandleFunc("/api/reconnect", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeAPIError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var request struct {
			Enabled bool `json:"enabled"`
		}
		if err := decodeRequest(w, r, &request); err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		state.mu.Lock()
		state.autoReconnect = request.Enabled
		state.settings.Reconnect.Enabled = request.Enabled
		waiting := !request.Enabled && (state.status == "Waiting for device" || state.status == "Port busy" || state.status == "Ambiguous")
		saveErr := state.saveSettingsLocked()
		state.mu.Unlock()
		if waiting {
			if err := state.disconnect("Idle", "Auto-reconnect turned off."); err != nil {
				writeAPIError(w, http.StatusInternalServerError, err.Error())
				return
			}
		}
		if saveErr != nil {
			writeAPIError(w, http.StatusInternalServerError, "could not save reconnect setting: "+saveErr.Error())
			return
		}
		writeJSON(w, http.StatusOK, state.snapshot(0))
	})
	mux.HandleFunc("/api/logging", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeAPIError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var request struct {
			Enabled bool `json:"enabled"`
		}
		if err := decodeRequest(w, r, &request); err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := state.setLogging(request.Enabled); err != nil {
			writeAPIError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, state.snapshot(0))
	})
	mux.Handle("/", http.FileServer(http.FS(assets)))
	return mux
}

func (s *desktopState) connect(name string, baud int, policy, resetLine string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("select a serial port first")
	}
	if baud < 50 || baud > 4000000 {
		return errors.New("baud rate must be between 50 and 4000000")
	}
	switch policy {
	case "hold-low", "reset", "assert-both":
	default:
		return errors.New("invalid open policy")
	}
	if resetLine == "" {
		resetLine = "RTS"
	}
	if resetLine != "RTS" && resetLine != "DTR" {
		return errors.New("reset line must be RTS or DTR")
	}
	ports, err := s.listPorts()
	if err != nil {
		return fmt.Errorf("could not verify port: %w", err)
	}
	var selected identity
	found := false
	for _, port := range ports {
		if port.Name == name {
			selected = identity{VID: port.VID, PID: port.PID, Serial: port.SerialNumber}
			found = true
			break
		}
	}
	if !found {
		return errors.New("serial port is no longer available; refresh the port list")
	}

	s.mu.Lock()
	if s.port != nil || s.status == "Connecting" {
		s.mu.Unlock()
		return errors.New("already connected or connecting")
	}
	continuing := s.status == "Waiting for device" || s.status == "Ambiguous" || s.status == "Port busy"
	s.generation++
	generation := s.generation
	s.status = "Connecting"
	s.message = "Opening " + name + "…"
	s.mu.Unlock()

	bits := &serial.ModemOutputBits{}
	if policy == "assert-both" {
		bits.DTR, bits.RTS = true, true
	}
	mode := &serial.Mode{
		BaudRate:          baud,
		DataBits:          8,
		Parity:            serial.NoParity,
		StopBits:          serial.OneStopBit,
		InitialStatusBits: bits,
	}
	port, err := s.openPort(name, mode)
	if err != nil {
		s.failConnect(generation, err)
		return fmt.Errorf("could not open %s: %w", name, err)
	}
	if err := port.SetReadTimeout(100 * time.Millisecond); err != nil {
		_ = port.Close()
		s.failConnect(generation, err)
		return fmt.Errorf("could not configure %s: %w", name, err)
	}
	if policy == "reset" {
		if err := pulseLines(port, false, false, "RTS"); err != nil {
			_ = port.Close()
			s.failConnect(generation, err)
			return fmt.Errorf("reset-on-connect failed: %w", err)
		}
	}

	s.mu.Lock()
	if s.generation != generation || s.status != "Connecting" {
		s.mu.Unlock()
		_ = port.Close()
		return errors.New("connection attempt was cancelled")
	}
	s.port = port
	s.portName = name
	s.baud = baud
	s.openPolicy = policy
	s.resetLine = resetLine
	s.device = selected
	s.dtr, s.rts = bits.DTR, bits.RTS
	s.settings.Serial.Baud = uint(baud)
	s.settings.Serial.OpenPolicy = policy
	s.settings.Serial.ResetLine = strings.ToLower(resetLine)
	if !continuing {
		s.bytesRead, s.linesRead, s.resets = 0, 0, 0
		s.startedAt = time.Now()
	}
	s.status = "Connected"
	if continuing {
		s.message = "Reconnected to " + name + "."
		if s.logger != nil {
			if err := s.logger.Marker("reconnected " + name); err != nil {
				s.loggerStatus = "Error: " + err.Error()
			}
		} else {
			s.startLoggerLocked()
		}
	} else {
		s.message = "Connected. Waiting for serial data."
		s.startLoggerLocked()
	}
	if err := s.saveSettingsLocked(); err != nil {
		s.message = "Connected, but settings could not be saved: " + err.Error()
	}
	s.addEventLocked("Connected to "+name, time.Now(), nil)
	s.mu.Unlock()
	go s.readLoop(port, generation)
	return nil
}

func (s *desktopState) failConnect(generation uint64, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.generation == generation {
		s.status = "Error"
		s.message = err.Error()
	}
}

func (s *desktopState) readLoop(port serial.Port, generation uint64) {
	assembler := core.Assembler{}
	buffer := make([]byte, 4096)
	for {
		n, err := port.Read(buffer)
		s.mu.Lock()
		if s.generation != generation || s.port != port {
			s.mu.Unlock()
			return
		}
		if n > 0 {
			s.bytesRead += uint64(n)
			for _, line := range assembler.Feed(buffer[:n], time.Now()) {
				s.addLineLocked(line)
			}
		}
		if n == 0 && err == nil {
			if line := assembler.PartialFlush(time.Now()); line != nil {
				s.addLineLocked(*line)
			}
		}
		if err != nil {
			if line := assembler.PartialFlush(time.Now()); line != nil {
				s.addLineLocked(*line)
			}
		}
		s.mu.Unlock()
		if err != nil {
			s.readFailed(generation, port, err)
			return
		}
	}
}

func (s *desktopState) addLineLocked(line core.Line) {
	s.linesRead++
	s.addEventLocked(line.Text, line.Timestamp, line.Raw)
	if reason, ok := core.ResetReason(line.Text); ok {
		s.resets++
		if s.logger != nil {
			if err := s.logger.Marker("reset detected: " + reason); err != nil {
				s.loggerStatus = "Error: " + err.Error()
			}
		}
	}
	if s.logger != nil {
		if err := s.logger.WriteLine(line.Kind, line.Text, line.Raw); err != nil {
			s.loggerStatus = "Error: " + err.Error()
			s.message = "Serial is connected, but logging failed: " + err.Error()
		}
	}
}

func (s *desktopState) addEventLocked(text string, timestamp time.Time, raw []byte) {
	s.nextEventID++
	event := desktopEvent{ID: s.nextEventID, Text: text, Timestamp: timestamp.Format(time.RFC3339Nano)}
	if len(raw) > 0 {
		event.Hex = hex.EncodeToString(raw)
	}
	s.events = append(s.events, event)
	if len(s.events) > 2000 {
		s.events = append([]desktopEvent(nil), s.events[len(s.events)-2000:]...)
	}
}

func (s *desktopState) readFailed(generation uint64, port serial.Port, err error) {
	s.mu.Lock()
	if s.generation != generation || s.port != port {
		s.mu.Unlock()
		return
	}
	s.port = nil
	s.generation++
	reconnectGeneration := s.generation
	reconnect := s.autoReconnect
	if reconnect {
		s.status = "Waiting for device"
		s.message = "Serial read failed: " + err.Error() + ". Waiting to reconnect."
	} else {
		s.status = "Error"
		s.message = "Serial read failed: " + err.Error()
	}
	if s.logger != nil {
		if markerErr := s.logger.Marker("disconnected (read error)"); markerErr != nil {
			s.loggerStatus = "Error: " + markerErr.Error()
		}
		if !reconnect {
			closeErr := s.logger.Close()
			s.logger = nil
			if closeErr != nil {
				s.loggerStatus = "Error: " + closeErr.Error()
			} else if strings.HasPrefix(s.loggerStatus, "Logging") {
				s.loggerStatus = loggingOffStatus(s.loggingEnabled)
			}
		} else if s.loggerStatus == "" || strings.HasPrefix(s.loggerStatus, "Logging") {
			s.loggerStatus = "Logging"
		}
	}
	s.addEventLocked("Disconnected: "+err.Error(), time.Now(), nil)
	s.mu.Unlock()
	if closeErr := port.Close(); closeErr != nil {
		s.mu.Lock()
		s.message += " Port close failed: " + closeErr.Error()
		s.mu.Unlock()
	}
	if reconnect {
		go s.reconnectLoop(reconnectGeneration)
	}
}

func (s *desktopState) reconnectLoop(generation uint64) {
	for {
		s.mu.Lock()
		if s.generation != generation || !s.autoReconnect || s.status == "Idle" || s.status == "Released" {
			s.mu.Unlock()
			return
		}
		name, baud, dtr, rts := s.portName, s.baud, s.dtr, s.rts
		selected, policy, resetLine := s.device, s.openPolicy, s.resetLine
		s.mu.Unlock()

		ports, err := s.listPorts()
		if err == nil {
			matches := matchingDesktopPorts(ports, selected, name)
			if len(matches) > 1 {
				names := make([]string, 0, len(matches))
				for _, match := range matches {
					names = append(names, match.Name)
				}
				s.mu.Lock()
				if s.generation == generation {
					s.status = "Ambiguous"
					s.message = "Multiple matching devices found: " + strings.Join(names, ", ")
				}
				s.mu.Unlock()
			} else if len(matches) == 1 {
				name = matches[0].Name
				mode := &serial.Mode{
					BaudRate:          baud,
					DataBits:          8,
					Parity:            serial.NoParity,
					StopBits:          serial.OneStopBit,
					InitialStatusBits: &serial.ModemOutputBits{DTR: dtr, RTS: rts},
				}
				port, openErr := s.openPort(name, mode)
				if openErr == nil {
					openErr = port.SetReadTimeout(100 * time.Millisecond)
				}
				if openErr == nil {
					s.mu.Lock()
					if s.generation == generation && s.autoReconnect {
						s.port = port
						s.portName = name
						s.device = identity{VID: matches[0].VID, PID: matches[0].PID, Serial: matches[0].SerialNumber}
						s.status = "Connected"
						s.message = "Reconnected to " + name + "."
						s.openPolicy = policy
						s.resetLine = resetLine
						if s.logger != nil {
							if markerErr := s.logger.Marker("reconnected " + name); markerErr != nil {
								s.loggerStatus = "Error: " + markerErr.Error()
							}
						} else {
							s.startLoggerLocked()
						}
						s.addEventLocked("Reconnected to "+name, time.Now(), nil)
						s.mu.Unlock()
						go s.readLoop(port, generation)
						return
					}
					s.mu.Unlock()
					_ = port.Close()
					return
				}
				if port != nil {
					_ = port.Close()
				}
				s.mu.Lock()
				if s.generation == generation {
					s.status = "Port busy"
					s.message = "Could not reopen " + name + ": " + openErr.Error() + ". Retrying."
				}
				s.mu.Unlock()
				time.Sleep(time.Second)
				continue
			} else {
				s.mu.Lock()
				if s.generation == generation {
					s.status = "Waiting for device"
					s.message = "Waiting for the selected device to reappear."
				}
				s.mu.Unlock()
			}
		} else {
			s.mu.Lock()
			if s.generation == generation {
				s.status = "Waiting for device"
				s.message = "Port scan failed: " + err.Error()
			}
			s.mu.Unlock()
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func matchingDesktopPorts(ports []*enumerator.PortDetails, device identity, originalName string) []*enumerator.PortDetails {
	var matches []*enumerator.PortDetails
	for _, port := range ports {
		match := false
		switch {
		case device.Serial != "":
			match = strings.EqualFold(port.VID, device.VID) &&
				strings.EqualFold(port.PID, device.PID) &&
				strings.EqualFold(port.SerialNumber, device.Serial)
		case device.VID != "" && device.PID != "":
			match = strings.EqualFold(port.VID, device.VID) && strings.EqualFold(port.PID, device.PID)
		default:
			match = port.Name == originalName
		}
		if match {
			matches = append(matches, port)
		}
	}
	return matches
}

func (s *desktopState) disconnect(status, message string) error {
	s.mu.Lock()
	port := s.port
	logger := s.logger
	s.port = nil
	s.logger = nil
	s.generation++
	s.status = status
	s.message = message
	s.loggerStatus = loggingOffStatus(s.loggingEnabled)
	var closeErr error
	if logger != nil {
		marker := "disconnected"
		if status == "Released" {
			marker = "released for flashing"
		}
		closeErr = errors.Join(logger.Marker(marker), logger.Close())
	}
	s.mu.Unlock()
	if port != nil {
		closeErr = errors.Join(closeErr, port.Close())
	}
	if closeErr != nil {
		s.mu.Lock()
		s.message += " Close failed: " + closeErr.Error()
		s.loggerStatus = "Error: " + closeErr.Error()
		s.mu.Unlock()
	}
	return closeErr
}

func (s *desktopState) send(text, ending string) error {
	if len(text) > 8192 {
		return errors.New("command is too long (maximum 8192 bytes)")
	}
	suffix, ok := map[string]string{"none": "", "lf": "\n", "cr": "\r", "crlf": "\r\n"}[strings.ToLower(ending)]
	if !ok {
		return errors.New("invalid line ending")
	}
	data := []byte(text + suffix)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.port == nil {
		return errors.New("connect to a serial port before sending")
	}
	n, err := s.port.Write(data)
	if err != nil {
		return fmt.Errorf("send failed: %w", err)
	}
	if n != len(data) {
		return io.ErrShortWrite
	}
	s.addEventLocked("> "+text, time.Now(), nil)
	if s.logger != nil {
		if err := s.logger.WriteLine('>', text, nil); err != nil {
			s.loggerStatus = "Error: " + err.Error()
		}
	}
	return nil
}

func (s *desktopState) action(action string) error {
	if action == "release" {
		return s.disconnect("Released", "Port released for flashing. Connect again when ready.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.port == nil {
		return errors.New("connect to a serial port first")
	}
	switch action {
	case "reset":
		if err := pulseLines(s.port, s.dtr, s.rts, s.resetLine); err != nil {
			return fmt.Errorf("reset failed: %w", err)
		}
		s.message = "Reset signal sent."
	case "boot":
		if s.resetLine == "DTR" {
			return errors.New("Boot is unavailable when DTR is the reset line")
		}
		if err := bootSequence(s.port, s.dtr, s.rts); err != nil {
			return fmt.Errorf("boot sequence failed: %w", err)
		}
		s.message = "Boot sequence sent."
	default:
		return errors.New("unknown action")
	}
	return nil
}

func (s *desktopState) setLine(line string, value bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.port == nil {
		return errors.New("connect to a serial port first")
	}
	var err error
	switch strings.ToLower(line) {
	case "dtr":
		err = s.port.SetDTR(value)
		if err == nil {
			s.dtr = value
		}
	case "rts":
		err = s.port.SetRTS(value)
		if err == nil {
			s.rts = value
		}
	default:
		return errors.New("line must be DTR or RTS")
	}
	if err != nil {
		return fmt.Errorf("could not set %s: %w", strings.ToUpper(line), err)
	}
	return nil
}

func pulseLines(port serial.Port, dtr, rts bool, resetLine string) (result error) {
	defer func() {
		result = errors.Join(result, port.SetDTR(dtr), port.SetRTS(rts))
	}()
	if resetLine == "DTR" {
		if err := port.SetRTS(false); err != nil {
			return err
		}
		if err := port.SetDTR(true); err != nil {
			return err
		}
		time.Sleep(100 * time.Millisecond)
		if err := port.SetDTR(false); err != nil {
			return err
		}
	}
	if resetLine != "DTR" {
		if err := port.SetDTR(false); err != nil {
			return err
		}
		if err := port.SetRTS(true); err != nil {
			return err
		}
		time.Sleep(100 * time.Millisecond)
		if err := port.SetRTS(false); err != nil {
			return err
		}
	}
	return nil
}

func bootSequence(port serial.Port, dtr, rts bool) (result error) {
	defer func() {
		result = errors.Join(result, port.SetDTR(dtr), port.SetRTS(rts))
	}()
	if err := port.SetDTR(false); err != nil {
		return err
	}
	if err := port.SetRTS(true); err != nil {
		return err
	}
	time.Sleep(100 * time.Millisecond)
	if err := port.SetDTR(true); err != nil {
		return err
	}
	if err := port.SetRTS(false); err != nil {
		return err
	}
	time.Sleep(50 * time.Millisecond)
	if err := port.SetDTR(false); err != nil {
		return err
	}
	return nil
}

func (s *desktopState) setLogging(enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loggingEnabled == enabled {
		return nil
	}
	s.loggingEnabled = enabled
	s.settings.Log.Enabled = enabled
	if !enabled {
		saveErr := s.saveSettingsLocked()
		if s.logger != nil {
			logger := s.logger
			s.logger = nil
			err := errors.Join(saveErr, logger.Marker("logging stopped"), logger.Close())
			if err != nil {
				s.loggerStatus = "Error: " + err.Error()
				return err
			}
		}
		s.loggerStatus = "Off"
		s.message = "Logging is off."
		return saveErr
	}
	s.loggerStatus = "On (starts when connected)"
	if s.port != nil {
		s.startLoggerLocked()
	}
	return s.saveSettingsLocked()
}

func (s *desktopState) saveSettingsLocked() error {
	return core.SaveSettings(s.settingsPath, s.settings)
}

func (s *desktopState) startLoggerLocked() {
	if !s.loggingEnabled {
		s.loggerStatus = "Off"
		return
	}
	logger, err := core.OpenLogger(s.logFolder, s.logSettings.Template, s.logSettings.Label, s.portName, "", s.baud, false, s.logSettings.UTC)
	if err != nil {
		s.loggerStatus = "Error: " + err.Error()
		s.message = "Connected, but could not start logging: " + err.Error()
		return
	}
	s.logger = logger
	s.loggerStatus = "Logging"
	if s.logSettings.Raw {
		s.loggerStatus = "Logging (text only; raw capture unavailable)"
	}
	if err := logger.Marker("connected " + s.portName); err != nil {
		s.loggerStatus = "Error: " + err.Error()
	}
}

func loggingOffStatus(enabled bool) string {
	if enabled {
		return "On (starts when connected)"
	}
	return "Off"
}

func (s *desktopState) snapshot(after uint64) map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	events := make([]desktopEvent, 0)
	for _, event := range s.events {
		if event.ID > after {
			events = append(events, event)
		}
	}
	logFile := ""
	logFileSize := int64(0)
	if s.logger != nil {
		logFile = s.logger.Name()
		info, err := os.Stat(s.logger.TextPath)
		if err != nil {
			s.loggerStatus = "Error: could not read log size: " + err.Error()
			s.message = "Could not read log file size: " + err.Error()
		} else {
			logFileSize = info.Size()
		}
	}
	elapsed := int64(0)
	if !s.startedAt.IsZero() && s.status != "Idle" {
		elapsed = int64(time.Since(s.startedAt).Seconds())
	}
	return map[string]any{
		"status":         s.status,
		"message":        s.message,
		"port":           s.portName,
		"vid":            s.device.VID,
		"pid":            s.device.PID,
		"baud":           s.baud,
		"bytes":          s.bytesRead,
		"lines":          s.linesRead,
		"resets":         s.resets,
		"elapsedSeconds": elapsed,
		"loggingEnabled": s.loggingEnabled,
		"loggerStatus":   s.loggerStatus,
		"logFile":        logFile,
		"logBytes":       logFileSize,
		"logFolder":      filepath.Base(s.logFolder),
		"openPolicy":     s.openPolicy,
		"resetLine":      s.resetLine,
		"dtr":            s.dtr,
		"rts":            s.rts,
		"autoReconnect":  s.autoReconnect,
		"nextEventID":    s.nextEventID,
		"events":         events,
	}
}

func decodeRequest(w http.ResponseWriter, r *http.Request, target any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("invalid request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		fmt.Printf("could not write API response: %v\n", err)
	}
}

func writeAPIError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
