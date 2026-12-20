package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"go.bug.st/serial"
	"go.bug.st/serial/enumerator"
)

func TestDesktopHandlerListsPorts(t *testing.T) {
	state := newDesktopState(filepath.Join(t.TempDir(), "esl.exe"))
	handler := desktopHandler(fstest.MapFS{}, state)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/ports", nil))

	if response.Code != http.StatusOK {
		t.Fatalf("GET /api/ports status = %d, want %d", response.Code, http.StatusOK)
	}
	var result struct {
		Ports []struct {
			Name string `json:"name"`
		} `json:"ports"`
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatalf("decode ports response: %v", err)
	}
	if result.Ports == nil {
		t.Fatal("ports response is null; want an array")
	}
}

func TestDesktopHandlerRejectsNonGetPorts(t *testing.T) {
	state := newDesktopState(filepath.Join(t.TempDir(), "esl.exe"))
	handler := desktopHandler(fstest.MapFS{}, state)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/ports", nil))

	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/ports status = %d, want %d", response.Code, http.StatusMethodNotAllowed)
	}
}

func TestDesktopHandlerServesEmbeddedUI(t *testing.T) {
	assets, err := fs.Sub(frontendEmbed, "frontend")
	if err != nil {
		t.Fatal(err)
	}
	handler := desktopHandler(assets, newDesktopState(filepath.Join(t.TempDir(), "esl.exe")))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))

	if response.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want %d", response.Code, http.StatusOK)
	}
	if !strings.Contains(response.Body.String(), "Serial monitor") {
		t.Fatal("embedded page does not contain the serial monitor UI")
	}
}

func TestDesktopSerialConnectReceiveSendAndDisconnect(t *testing.T) {
	state := newDesktopState(filepath.Join(t.TempDir(), "esl.exe"))
	state.loggingEnabled = false
	port := newMockDesktopPort()
	state.listPorts = func() ([]*enumerator.PortDetails, error) {
		return []*enumerator.PortDetails{{Name: "COM_TEST", VID: "303A", PID: "1001", SerialNumber: "device-1"}}, nil
	}
	state.openPort = func(name string, mode *serial.Mode) (serial.Port, error) {
		if name != "COM_TEST" {
			t.Fatalf("opened port = %q, want COM_TEST", name)
		}
		if mode.BaudRate != 9600 || mode.DataBits != 8 || mode.Parity != serial.NoParity || mode.StopBits != serial.OneStopBit {
			t.Fatalf("unexpected serial mode: %+v", mode)
		}
		if mode.InitialStatusBits == nil || mode.InitialStatusBits.DTR || mode.InitialStatusBits.RTS {
			t.Fatalf("Hold low did not initialize both modem lines low: %+v", mode.InitialStatusBits)
		}
		return port, nil
	}
	handler := desktopHandler(fstest.MapFS{}, state)

	connect := httptest.NewRecorder()
	handler.ServeHTTP(connect, httptest.NewRequest(http.MethodPost, "/api/connect", bytes.NewBufferString(
		`{"port":"COM_TEST","baud":9600,"openPolicy":"hold-low","resetLine":"RTS"}`,
	)))
	if connect.Code != http.StatusOK {
		t.Fatalf("POST /api/connect status = %d, body: %s", connect.Code, connect.Body.String())
	}
	if port.readTimeout != 100*time.Millisecond {
		t.Fatalf("read timeout = %s, want 100ms", port.readTimeout)
	}

	port.reads <- []byte("hello\r\nrst:0x1 (SW_CPU_RESET)\r\n")
	deadline := time.Now().Add(time.Second)
	for {
		snapshot := state.snapshot(0)
		if snapshot["lines"].(uint64) == 2 && snapshot["resets"].(uint64) == 1 {
			if snapshot["bytes"].(uint64) != uint64(len("hello\r\nrst:0x1 (SW_CPU_RESET)\r\n")) {
				t.Fatalf("received byte count = %d", snapshot["bytes"])
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("serial reader did not deliver both lines")
		}
		time.Sleep(10 * time.Millisecond)
	}

	send := httptest.NewRecorder()
	handler.ServeHTTP(send, httptest.NewRequest(http.MethodPost, "/api/send", bytes.NewBufferString(
		`{"text":"status","ending":"crlf"}`,
	)))
	if send.Code != http.StatusOK {
		t.Fatalf("POST /api/send status = %d, body: %s", send.Code, send.Body.String())
	}
	port.mu.Lock()
	written := string(port.writes)
	port.mu.Unlock()
	if written != "status\r\n" {
		t.Fatalf("serial output = %q, want %q", written, "status\r\n")
	}

	disconnect := httptest.NewRecorder()
	handler.ServeHTTP(disconnect, httptest.NewRequest(http.MethodPost, "/api/disconnect", nil))
	if disconnect.Code != http.StatusOK {
		t.Fatalf("POST /api/disconnect status = %d", disconnect.Code)
	}
	if state.snapshot(0)["status"] != "Idle" {
		t.Fatalf("state after disconnect = %v, want Idle", state.snapshot(0)["status"])
	}
}

func TestMatchingDesktopPortsUsesDeviceIdentity(t *testing.T) {
	ports := []*enumerator.PortDetails{
		{Name: "COM3", VID: "303A", PID: "1001", SerialNumber: "one"},
		{Name: "COM8", VID: "303A", PID: "1001", SerialNumber: "two"},
	}
	matches := matchingDesktopPorts(ports, identity{VID: "303A", PID: "1001", Serial: "two"}, "COM4")
	if len(matches) != 1 || matches[0].Name != "COM8" {
		t.Fatalf("identity match = %v, want COM8", matches)
	}
	matches = matchingDesktopPorts(ports, identity{VID: "303A", PID: "1001"}, "COM4")
	if len(matches) != 2 {
		t.Fatalf("ambiguous VID:PID match count = %d, want 2", len(matches))
	}
}

type mockDesktopPort struct {
	mu          sync.Mutex
	reads       chan []byte
	closed      chan struct{}
	closeOnce   sync.Once
	writes      []byte
	readTimeout time.Duration
}

func newMockDesktopPort() *mockDesktopPort {
	return &mockDesktopPort{reads: make(chan []byte, 1), closed: make(chan struct{})}
}

func (p *mockDesktopPort) SetMode(*serial.Mode) error { return nil }
func (p *mockDesktopPort) Read(data []byte) (int, error) {
	select {
	case value := <-p.reads:
		return copy(data, value), nil
	case <-p.closed:
		return 0, io.EOF
	}
}
func (p *mockDesktopPort) Write(data []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.writes = append(p.writes, data...)
	return len(data), nil
}
func (p *mockDesktopPort) Drain() error             { return nil }
func (p *mockDesktopPort) ResetInputBuffer() error  { return nil }
func (p *mockDesktopPort) ResetOutputBuffer() error { return nil }
func (p *mockDesktopPort) SetDTR(bool) error        { return nil }
func (p *mockDesktopPort) SetRTS(bool) error        { return nil }
func (p *mockDesktopPort) GetModemStatusBits() (*serial.ModemStatusBits, error) {
	return nil, errors.New("not implemented")
}
func (p *mockDesktopPort) SetReadTimeout(timeout time.Duration) error {
	p.readTimeout = timeout
	return nil
}
func (p *mockDesktopPort) Close() error {
	p.closeOnce.Do(func() { close(p.closed) })
	return nil
}
func (p *mockDesktopPort) Break(time.Duration) error { return nil }
