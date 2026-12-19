# Serial monitor and logger specification

Dec 19, 2026 · @EdTech

## Overview and goals

The tool is a small desktop serial monitor for one microcontroller at a time. It streams text from the board to the screen and to a log file, and it keeps the session alive through board resets and USB re-enumeration. It is built for long logging runs on ESP32 boards, where PuTTY drops the session and the Arduino IDE monitor offers no file logging.

The tool is called embedded-serial-logger, esl for short. The executable is esl.exe on Windows and esl on macOS and Linux.

v1 has four goals:

1. No line is lost because the board reset. The session survives resets, cable replugs and COM number changes without the user touching anything.
2. Every received line reaches disk with a host timestamp, in a file whose name and folder the user chose before or during the session.
3. One small executable per platform, with nothing to install beyond the operating system’s own webview.
4. The tool keeps up with continuous output at 921600 baud with no dropped bytes and no visible UI lag.

## Scope

v1 covers a single port with a user-selected baud rate and full text logging. It includes auto reconnect, file naming and rotation, per-line timestamps, reset markers, a release-for-flashing control, DTR and RTS controls, display filters, a send box, saved settings and a headless command-line mode.

These are deliberately left out of v1 and listed in the roadmap: monitoring several ports at once, live plotting, binary protocol decoding, crash backtrace decoding, network serial, and auto-update.

## Platforms and technology stack

The tool is written in Go, with go.bug.st/serial for port access and Wails v3 for the window. Windows 10 and 11 are the primary targets; macOS and Linux builds come from the same code.

| Component | Choice | Notes |
| --- | --- | --- |
| Language | Go 1.26 or newer | Wails v3 requires Go 1.26 at minimum ([release notes](https://newreleases.io/project/github/wailsapp/wails/release/v3.0.0)) |
| Serial access | [go.bug.st/serial](https://pkg.go.dev/go.bug.st/serial) v1.8.x | Pure Go on Windows, no cgo; v1.8.0 is in Debian as of July 2026 ([tracker](https://tracker.debian.org/pkg/golang-github-bugst-go-serial)) |
| Port discovery | go.bug.st/serial/enumerator | Gives VID, PID and USB serial number for reconnect matching |
| Window shell | Wails v3.0.x | Stable v3.0.0 shipped 26 October 2026; v2 gets bug fixes only, until 26 April 2027 ([tutorial and status](https://tech-insider.org/wails-v3-tutorial-go-desktop-app-diskscout-13-steps-70-min/)) |
| Frontend | Plain TypeScript and CSS, built with Vite | No UI framework, to keep the bundle small and the console fast |
| Log writing | Go standard library (os, bufio) | No dependency |
| Settings | JSON file in the user config folder | Located with os.UserConfigDir |
| Command-line flags | Go standard library (flag) | No dependency |

### What a Wails build produces

A Wails build produces one native executable. The HTML, CSS and JavaScript are compiled into the binary with go:embed, so no web files ship beside it and no browser is bundled. At runtime the window renders in the operating system’s own webview: WebView2 on Windows, WebKit on macOS and WebKitGTK on Linux. WebView2 is already present on Windows 11 and on most Windows 10 machines.

Node.js and npm are needed on the build machine only, to bundle the frontend. Users of the finished executable need neither.

### cgo by platform

| Platform | cgo needed | Build machine needs |
| --- | --- | --- |
| Windows | No | Go, Node.js, Wails CLI |
| macOS | Yes | Xcode command line tools (clang included) |
| Linux | Yes | gcc plus the GTK4 and WebKitGTK 6.0 development packages |

On your Windows machine this means no gcc is required. Each platform is built on its own operating system, or in CI runners for each one.

### Toolchain compatibility

Checked against the development machine on 19 December 2026, which runs go1.27.0 windows/amd64. Everything builds on it; one upgrade is recommended.

| Dependency | Requirement | Status on go1.27.0 |
| --- | --- | --- |
| Go toolchain | Wails v3 needs Go 1.26 or newer and recommends 1.26.10 or 1.27.3 or later ([v3.0.0 notes](https://newreleases.io/project/github/wailsapp/wails/release/v3.0.0)) | Works. Upgrade to 1.27.3 or later for the crypto/x509 fix (CVE-2026-111943) |
| go.bug.st/serial | v1.8.0 published 15 July 2026 ([pkg.go.dev](https://pkg.go.dev/go.bug.st/serial)); targets older Go versions | Works. Go builds modules that declare an older go version without change |
| Mode.InitialStatusBits | Present in v1.8.0; when nil, the library sets DTR and RTS high on open | Available. The tool must always set it, or opening resets the board |
| Wails CLI (wails3) | Installed with go install; separate from the v2 wails CLI | Works. Pin an exact v3 version in go.mod |
| Node.js and npm | Needed at build time for the Vite frontend; a current LTS release | Node 26 LTS installed, which meets Vite 7 and 8’s minimum of Node 20.19+ or 22.12+ and is supported to April 2029 ([Node releases](https://nodejs.org/en/about/releases/), [Vite 8 notes](https://vite.dev/blog/announcing-vite8)) |
| WebView2 Runtime | Needed at run time on Windows | Run wails3 doctor to confirm |

The 1.27.3 fix blocks a set of intermediate CA certificates and only affects HTTPS certificate checks. The serial tool makes no network calls, so the upgrade is good practice rather than a blocker. Setup on this machine:

```
# install the latest Go 1.27.x from go.dev/dl, then:
go install github.com/wailsapp/wails/v3/cmd/wails3@latest
wails3 doctor
```

### One executable, two modes

All serial, logging and reconnect logic lives in one Go package with no Wails import. The single esl executable runs in one of two modes:

- Desktop mode (the default): esl opens the Wails window.
- Headless mode: esl --cli, plus flags, logs to the file and the terminal with no window. main() checks for --cli before Wails starts, so no webview is ever created.

A single executable brings two platform details. On Windows, esl is built as a GUI program, so in headless mode it attaches to the parent console (AttachConsole) to print its output. Windows shells do not wait for a GUI program to finish, so headless runs from a terminal use `start /wait esl --cli ...` in cmd or `Start-Process esl -ArgumentList '--cli ...' -Wait -NoNewWindow` in PowerShell. Scheduled tasks need no console and simply log to the file. On Linux, the executable links GTK4 and WebKitGTK even in headless mode, so a headless machine such as a Raspberry Pi needs those libraries installed.

## Architecture

The port manager is the only code that opens or closes the port. Everything below it runs the same whether the front end is the Wails window or the CLI.

*Diagram: Every line reaches the file first; the screen takes what it can keep up with (data flow · core package and its two front ends)*

Received bytes flow down one path: reader, line assembler, then a split to the log writer and the UI queue. The log writer is never made to wait for the screen. Commands from the window (send, reset, release) go back up to the port manager, which owns the DTR and RTS lines.

## Connection lifecycle and auto reconnect

The session belongs to the device, not to the COM port. Once connected, the tool keeps reading until the user presses Disconnect, whatever happens to the port underneath.

### Connection states

| State | Meaning | Leaves when |
| --- | --- | --- |
| Idle | No port selected or user disconnected | User presses Connect |
| Connecting | Opening the port and applying settings | Open succeeds, or fails into Waiting |
| Connected | Reading and logging | Read error, user disconnect, or Release |
| Waiting for device | Port gone or busy; polling for it | Matching device appears and opens |
| Released | Port closed on purpose so a flasher can use it | User resumes, or auto resume fires |

### Device identity

On the first successful connect the tool records the device’s identity: USB VID, PID, USB serial number and port name. On every reconnect it looks for a port with the same VID, PID and serial number first, and falls back to the same port name. Windows can give a re-enumerated device a new COM number, so the name alone is not reliable. Ports with no USB details, such as a built-in UART, match by name only.

### Reconnect rules

1. A read that returns an error ends the Connected state. The tool writes a disconnect marker to the screen and the log, closes the port and enters Waiting for device.
2. A read that returns zero bytes with no error is a normal timeout, not a disconnect. The reader uses a 100 ms read timeout so it can notice stop requests promptly.
3. While waiting, the tool polls the enumerator every 250 ms. When the device reappears it reopens with the same settings and writes a reconnect marker that names the port and VID:PID.
4. A port that exists but cannot be opened (another program holds it, or Windows reports access denied) counts as busy. The tool keeps retrying every second and shows Port busy in the status bar.
5. Waiting has no timeout by default. The user can cancel at any time with Disconnect.
6. Changing the baud rate or framing while connected applies live through the library’s SetMode call, without closing the port.

### Reset lines on open

Most ESP32 boards wire RTS to the chip’s EN pin and DTR to GPIO0 through an auto-reset circuit, so toggling those lines resets the board. Opening a port can toggle them by accident. The tool offers three policies for what happens on open:

- Hold low (default): both lines stay deasserted, so connecting does not reset the board.
- Reset on connect: pulse RTS for 100 ms after opening, so the log starts from a clean boot.
- Leave to driver: the tool does not touch the lines.

Where the library version supports it, the lines are set in the open call itself (Mode.InitialStatusBits) so there is no glitch at all. Otherwise they are set immediately after open.

### Release for flashing

Release closes the port and enters Released, so esptool or the Arduino IDE can upload firmware. Auto resume is on by default and works as follows. The tool first waits until it has seen the port busy, which means the flasher has taken it. It then waits until the port is free again and reconnects, so the first boot after the upload is captured. If no flasher takes the port within 60 seconds, the tool stops waiting and shows a Resume button. This prevents the tool grabbing the port back before the user has started the upload.

## Functional requirements

All requirements below are in v1 unless marked otherwise. IDs are for referencing in issues and commits.

### Port and connection

| ID | Requirement |
| --- | --- |
| PC-1 | List available ports with name, description, VID:PID and USB serial number. Refresh on demand, and every 2 s while disconnected. |
| PC-2 | Baud rate from a preset list (300 to 2000000) or typed in as a custom value. Default 115200. |
| PC-3 | Data bits (5 to 8), parity (none, even, odd, mark, space) and stop bits (1, 1.5, 2) in an advanced panel. Default 8N1. |
| PC-4 | One Connect and Disconnect toggle. |
| PC-5 | Auto reconnect on by default, with a toggle to turn it off. Behaviour as in Connection lifecycle. |
| PC-6 | Baud and framing changes apply live while connected. |
| PC-7 | DTR and RTS policy on open: Hold low (default), Reset on connect, or Leave to driver. |
| PC-8 | Reset device button (pulses RTS for 100 ms) and Boot mode button (holds DTR during the reset pulse, to enter the ROM bootloader). |
| PC-9 | Release for flashing, with auto resume as in Connection lifecycle. |

### Logging

| ID | Requirement |
| --- | --- |
| LG-1 | Logging is a separate toggle from the connection, so the user can watch without writing a file. |
| LG-2 | Folder picker (default: a logs folder beside the executable) and a filename template field with a live preview of the resulting name. Tokens are defined in Log file format and naming. |
| LG-3 | Rename the current log while recording. The tool flushes and closes the file, renames it on disk, then reopens it in append mode. This avoids Windows refusing to rename an open file. |
| LG-4 | Start new file without disconnecting. It takes the current template or a name typed in at that moment. |
| LG-5 | Every line in the file carries a host timestamp, whether or not timestamps are shown on screen. |
| LG-6 | The writer flushes on every complete line and at least every 250 ms. |
| LG-7 | Rotation by size (default 50 MB) and optionally at local midnight. Continuation files take a \_part2, \_part3 suffix. |
| LG-8 | Never overwrite an existing file. If the name exists, append \_1, \_2 and so on. A setting switches to appending to the existing file instead. |
| LG-9 | Write markers for connect, disconnect, reconnect, release, resume, baud change and detected board reset. |
| LG-10 | Insert note: the user types a note and it is written to the log as a marker line, for example “changed sensor wiring”. |
| LG-11 | Option to also save the raw bytes to a .bin file beside the log. Target v1.1. |

### Display

| ID | Requirement |
| --- | --- |
| DS-1 | Scrollback of 20,000 lines by default, adjustable. Older lines drop off screen but stay in the file. |
| DS-2 | Autoscroll that pauses when the user scrolls up, with a Jump to latest button. |
| DS-3 | Show or hide timestamps on screen. |
| DS-4 | Filter to show only lines matching plain text or a regular expression. Highlight rules colour matching lines, with defaults for ERROR, WARN and the ESP-IDF E, W and I prefixes. |
| DS-5 | Search with next and previous. |
| DS-6 | Hex view toggle for the visible buffer. |
| DS-7 | ANSI colour codes from ESP-IDF logs are rendered on screen and stripped from the file by default. |
| DS-8 | Clear screen, which never touches the log file. |
| DS-9 | Status bar with connection state, port, baud, bytes and lines received, current log file name and size, and session duration. |

### Sending

| ID | Requirement |
| --- | --- |
| SD-1 | Input line that sends on Enter, with a line ending selector: none, LF, CR or CRLF. |
| SD-2 | Command history with up and down arrows, 50 entries, kept between sessions. |
| SD-3 | Sent lines appear on screen and in the log with a >> prefix. |

### Reset detection

| ID | Requirement |
| --- | --- |
| RD-1 | Detect the ESP32 ROM boot banner (a line starting rst:0x) and write a reset marker with the reason text the ROM prints, for example SW\_CPU\_RESET or POWERON\_RESET. |
| RD-2 | Count resets per session and show the count in the status bar. |
| RD-3 | Optional setting: start a new log file on every detected reset. Off by default. |

### Settings and headless mode

| ID | Requirement |
| --- | --- |
| ST-1 | Remember the last device identity, baud, framing, DTR and RTS policy, log folder, filename template, highlight rules and window size. |
| ST-2 | esl --cli takes the same options as flags and runs until interrupted with Ctrl+C. Flags are listed in Configuration and command-line flags. |

## User interface layout

The window is one screen with five horizontal bands and no tabs or dialogs in normal use. The default size is 1000 by 680 px, and the layout stays usable down to 720 by 480 px. Light and dark themes follow the system setting.

| Band | Contents |
| --- | --- |
| Connection bar | Port dropdown with refresh, baud dropdown with custom entry, Connect toggle, auto reconnect toggle, DTR and RTS policy, Reset, Boot and Release buttons, an Advanced button for framing |
| Log bar | Logging toggle, folder button, filename template field with live preview, Rename, New file, Insert note |
| Console | Monospace text area with the received lines, timestamps column (toggle), filter field, search, hex toggle, Clear, Jump to latest |
| Send bar | Input line, line ending selector, Send button |
| Status bar | State with a colour dot, port and VID:PID, baud, bytes and lines received, resets seen, log file name and size, session duration |

The console renders only the rows in view (virtual scrolling), so a 20,000-line scrollback stays fast. Keyboard shortcuts: Ctrl+K connect or disconnect, Ctrl+L clear screen, Ctrl+F search, Ctrl+N new log file, Ctrl+R reset device, End jump to latest.

## Log file format and naming

Log files are UTF-8 text, one received line per file line, each prefixed with a host timestamp. Anyone can open them in a text editor or parse them with a short script.

### File header

Each file starts with a short header block whose lines begin with #:

```
# esl 1.0.0
# started 2026-12-19 14:03:22.481 +00:00
# port COM5  usb 303A:1001  serial 48:CA:43:xx:xx:xx
# settings 115200 8N1  dtr/rts hold-low
```

### Line format

```
2026-12-19 14:03:22.481 | I (312) wifi: connected to AP
2026-12-19 14:03:25.002 # --- disconnected (read error) ---
2026-12-19 14:03:26.118 # --- reconnected COM5 (303A:1001) ---
2026-12-19 14:03:26.140 # --- reset detected: SW_CPU_RESET ---
2026-12-19 14:03:30.511 >> status
2026-12-19 14:03:41.000 # note: changed sensor wiring
```

A | marks received data, # marks a tool marker or note, and >> marks a line the user sent. The timestamp is the arrival time of the line’s first byte, in local time, to the millisecond. The time zone offset is in the header. A setting switches to UTC in ISO 8601 form.

### Line assembly rules

1. A line ends at LF. A CR directly before LF is dropped, and a lone CR also ends a line.
2. If 250 ms pass with no new byte, the pending partial line is emitted. Prompts without a newline still appear and still reach the file.
3. Bytes that are not valid UTF-8 are written as \\xNN escapes, so the file always stays valid text.
4. ANSI escape sequences are stripped from the file by default and kept on screen.

### Filename template

The default template is `{label}_{date}_{time}.log`, where label defaults to esp32.

| Token | Expands to | Example |
| --- | --- | --- |
| {label} | Free text the user sets per project | flowmeter |
| {date} | Local date at file start | 2026-12-19 |
| {time} | Local time at file start | 140322 |
| {port} | Port name, made safe for file names | COM5, ttyUSB0 |
| {baud} | Current baud rate | 115200 |
| {vidpid} | USB VID and PID | 303A-1001 |
| {n} | Session counter, increases with each new file | 3 |

Characters that are invalid in Windows file names are replaced with an underscore on every platform, so logs copy cleanly between machines.

## Configuration and command-line flags

Settings live in esl.json beside the executable, and logs go to a logs folder beside it, so the tool is portable: copy the folder to another PC or a USB stick and everything moves together. Relative paths in the file resolve against the executable’s folder. On macOS that is the folder holding the .app bundle, since writing inside the bundle would break its signature. If the folder is not writable (for example under Program Files), esl falls back to an esl folder in the user config directory (%AppData% on Windows, \~/Library/Application Support on macOS, \~/.config on Linux) and says so in the status bar. Flags given with --cli override the file for that run.

### Settings file

```json
{
  "device": { "port": "COM5", "vid": "303A", "pid": "1001", "serial": "48:CA:43:xx:xx:xx" },
  "serial": { "baud": 115200, "dataBits": 8, "parity": "none", "stopBits": 1, "dtrRts": "hold-low" },
  "reconnect": { "enabled": true, "pollMs": 250, "autoResumeAfterFlash": true },
  "log": { "enabled": true, "folder": "logs", "template": "{label}_{date}_{time}.log",
           "label": "esp32", "rotateMB": 50, "rotateDaily": false, "stripAnsi": true, "utc": false,
           "newFileOnReset": false, "ifExists": "suffix" },
  "display": { "scrollback": 20000, "showTimestamps": true, "highlights": [ { "match": "^E \\(", "color": "red" } ] },
  "send": { "lineEnding": "crlf", "history": [] }
}
```

### CLI flags

Headless mode starts with --cli; every flag below applies only in that mode.

| Flag | Meaning | Example |
| --- | --- | --- |
| -list | Print ports with VID:PID and serial number, then exit | -list |
| -port | Port name to open | -port COM5 |
| -match | Device identity to follow across reconnects (VID:PID or VID:PID:serial) | -match 303A:1001 |
| -baud | Baud rate | -baud 921600 |
| -framing | Data bits, parity, stop bits | -framing 8N1 |
| -dtr-rts | hold-low, reset or driver | -dtr-rts reset |
| -out | Log folder | -out D:/logs |
| -name | Filename template | -name “pump\_{date}\_{time}.log” |
| -rotate | Rotate size in MB | -rotate 100 |
| -no-reconnect | Exit on disconnect instead of waiting | -no-reconnect |
| -quiet | Write to the file only, nothing to the terminal | -quiet |

Example: `esl --cli -match 303A:1001 -baud 115200 -out D:/logs -name "flow_{date}_{time}.log"`

## Non-functional requirements

The tool must never drop received data, and it stays small and fast. The figures below are targets to measure in testing, not guarantees.

| Area | Target |
| --- | --- |
| Throughput | Continuous 921600 baud (about 92 KB/s) for 1 hour with zero dropped bytes |
| Screen latency | A received line appears on screen within 100 ms |
| Reconnect time | Port reopened within 1 s of the device reappearing |
| Crash durability | At most 250 ms of data missing from the file after a process kill or power cut; the file remains readable text |
| Startup | Window usable within 1 s on a mid-range laptop |
| Desktop binary size | Under 15 MB (estimate; record the real figure from the first release build) |
| Headless mode | Same executable; starts without creating a window or webview |
| Memory | Record idle and streaming figures, including the WebView2 processes; investigate anything above 200 MB |
| Soak | 24 hours of continuous logging with periodic resets and no growth in memory |
| Install | Portable: esl, esl.json and the logs folder sit together and need no admin rights; an installer is optional |

### Data priority rule

The file always wins over the screen. The reader passes every line to the log writer, which buffers in memory and flushes on schedule; it never waits on the UI. Lines go to the UI through a non-blocking queue batched at 20 updates per second. If the UI falls behind, the tool skips screen lines and shows a “N lines not shown” notice. The file still receives every line.

## Testing and acceptance criteria

v1 ships when every acceptance check below passes on Windows with real boards. Unit tests cover the core package without a window or hardware.

### Unit tests

The core package has table-driven tests for the line assembler (CRLF, lone CR, lines split across reads, the 250 ms partial flush, invalid UTF-8, ANSI stripping). It also covers the filename template, the reset banner parser, rotation, and the never-overwrite suffix rule. The reconnect state machine is tested against a fake port and a fake enumerator that can vanish and reappear on cue.

### Integration tests

Virtual serial pairs stand in for hardware: socat pseudo-terminals on Linux and com0com on Windows. A small Go test program writes known sequences at 921600 baud, and the test compares the log against them byte for byte.

### Test boards

At least three boards, one per reset behaviour: an ESP32 DevKit with a CP2102 bridge, a board with a CH340 bridge, and an ESP32-C3, C6 or S3 on its native USB port.

### Acceptance checks

- [ ] Connecting with the Hold low policy does not reset a CP2102 or CH340 board.
- [ ] Pressing EN 20 times during a 115200 stream gives 20 reset markers and no missing lines between them.
- [ ] A native USB board calling esp\_restart() every 10 s for 1 hour is followed with no user action.
- [ ] Unplugging and replugging the cable reconnects within 1 s, including when Windows assigns a new COM number.
- [ ] Release, then an upload from the Arduino IDE or esptool, then auto resume captures the first boot banner after the upload.
- [ ] A 1-hour run at 921600 baud logs a byte count that matches the device’s own counter.
- [ ] Killing the process mid-stream leaves a readable file with at most 250 ms missing.
- [ ] Renaming and starting a new file mid-session loses no lines across the boundary.
- [ ] The 24-hour soak test shows no memory growth.

## Roadmap for later versions

Later versions build on the same core package, so v1 must keep the reader, logger and UI cleanly separated.

| Version | Additions |
| --- | --- |
| v1.1 | Raw .bin capture beside the log (LG-11); ESP32 crash backtrace decoding through addr2line with a user-supplied ELF file; extraction of key=value or CSV lines into a separate .csv file |
| v1.2 | Simple live plot of numeric fields; trigger rules (a regex match starts a new file, plays a sound or runs a command) |
| v2 | Several ports at once, each with its own reader, log file and console pane; system tray mode for background logging (Wails v3 supports tray icons) |
| v3 | Network serial (an RFC 2217 or plain TCP bridge) and a read-only browser view of a live session from another machine |

## Assumptions and open questions

### Assumptions

- The development machine runs Windows 10 or 11 with go1.27.0, Node 26 LTS, and the WebView2 Runtime is present.
- Wails v3 is the stable line; v2 receives bug fixes only, until 26 April 2027.
- Device output is text (ASCII or UTF-8) with LF or CRLF line endings.
- One board per session in v1.
- Timestamps use the PC’s local clock; the board’s own uptime stamps, such as ESP-IDF’s I (312), stay in the text untouched.

### Decisions

- Name: embedded-serial-logger, esl for short.
- Default log folder: a logs folder beside the executable, for a portable setup.
- Headless logging: a --cli flag on the desktop executable rather than a separate binary.
- Build machine Node.js: 26 LTS.

## Sources

- [go.bug.st/serial on pkg.go.dev](https://pkg.go.dev/go.bug.st/serial)
- [Debian package tracker for go.bug.st/serial](https://tracker.debian.org/pkg/golang-github-bugst-go-serial)
- [Wails v3.0.0 release notes](https://newreleases.io/project/github/wailsapp/wails/release/v3.0.0)
- [Wails v3 tutorial and v2 maintenance status, Tech Insider](https://tech-insider.org/wails-v3-tutorial-go-desktop-app-diskscout-13-steps-70-min/)
- [Wails v2 for Windows: no cgo dependency](https://wails.io/blog/wails-v2-beta-for-windows)
- [Go 1.27.3 and 1.26.10 security release](https://www.openwall.com/lists/oss-security/2026/10/20/29)
