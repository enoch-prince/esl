# Serial monitor and logger specification

Dec 19, 2026 · @EPK

## Overview and goals

The tool is a small desktop serial monitor for one microcontroller at a time. It streams text from the board to the screen and to a log file, and it keeps the session alive through board resets and USB re-enumeration. It is built for long logging runs on ESP32 boards, where PuTTY drops the session and the Arduino IDE monitor offers no file logging.

The tool is called embedded-serial-logger, esl for short. The executable is esl.exe on Windows and esl on macOS and Linux.

v1 has five goals:

1. Reconnect logic never loses data. Every byte the operating system delivers while connected reaches the log file, or is counted and reported as lost. Bytes the board sends while its port does not exist on the PC (during USB re-enumeration) never reach the host and are outside this promise.
2. The session survives resets, cable replugs and COM number changes without the user touching anything.
3. Every received line reaches disk with a host timestamp, in a file whose name and folder the user chose before or during the session.
4. One small executable per platform, with nothing to install beyond the operating system’s own webview.
5. The tool keeps up with continuous output at 921600 baud with no dropped bytes and no visible UI lag.

## Scope

v1 covers a single port with a user-selected baud rate and full text logging. It includes auto reconnect, file naming and rotation, per-line timestamps, reset markers, a release-for-flashing control, DTR and RTS controls, display filters, a send box, saved settings and a headless command-line mode.

esl supports both kinds of USB serial connection: boards on their chip’s native USB port, and boards behind a USB to serial converter of any common make. Supported connection types sets out how each behaves and what esl does about it.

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

The session belongs to the device, not to the COM port. Once connected, esl keeps reading until the user presses Disconnect, whatever happens to the port underneath.

### Supported connection types

esl works the same way for native USB boards and for converters; the differences are in what happens on a reset and which defaults apply.

| Type | Examples (USB VID) | On a board reset | How esl follows it | Reset and Boot buttons |
| --- | --- | --- | --- | --- |
| Native USB, USB Serial/JTAG | ESP32-C3, C6, S3, H2 (303A) | Port disappears, then reappears | Waiting for device, then reconnect; matched by serial number | Work; the USB peripheral maps DTR and RTS to reset |
| Native USB, USB OTG CDC | ESP32-S2 or S3 running a TinyUSB CDC console (303A) | Port disappears; in download mode it may return with a different PID | Waiting for device, then reconnect under the application’s identity | Work only if the firmware handles them |
| USB to serial converter | Silicon Labs CP210x (10C4); WCH CH340, CH343, CH9102 (1A86); FTDI FT232R, FT231X (0403); Prolific PL2303 (067B) | Port stays open; data pauses during the reboot | Stays Connected; the reset banner gives the reset marker | Work through the board’s auto-reset circuit |
| Other | Any other VID, built-in UARTs, Bluetooth serial ports | Varies | Treated as a converter; matched by port name when there is no USB identity | Depend on the board’s wiring; see Reset line |

When it connects, esl classifies the port by its VID: 303A is native USB, the converter VIDs above are converters, and anything else is Other. The type shows in the port list and the status bar, and the user can override it. The type sets two defaults: the resume trigger after Release (Re-enumeration for native USB, Manual otherwise) and which rows of the hardware matrix apply.

The Reset line setting chooses which line the Reset button pulses: RTS (default, for the ESP32 auto-reset circuit) or DTR (for boards that reset on DTR, such as Arduino Uno style boards). With DTR selected, the Boot button is disabled.

### Connection states

| State | Meaning | Leaves when |
| --- | --- | --- |
| Idle | No port selected, or the user disconnected | User presses Connect |
| Connecting | Opening the port and applying settings | Open succeeds, or fails into Waiting or Port busy |
| Connected | Reading and logging | Read error, user disconnect, or Release |
| Waiting for device | No port matches the device identity | Exactly one matching port appears and opens |
| Port busy | The matching port exists but another program holds it | The port opens |
| Ambiguous | Two or more ports match the identity | User picks one, or all but one disappear |
| Released | Port closed on purpose so a flasher can use it | A resume trigger fires, or the user resumes |

The logger has its own state (Logging, Off, Logger error), described under Durability and data loss. A connection state never hides a logger error.

### Device identity matching

On the first successful connect esl records the device identity: USB VID, PID, USB serial number when the device reports one, and port name. Every reconnect applies these rules in order:

1. Identity with a serial number: only a port with the same VID, PID and serial number matches. The port name is ignored, so a new COM number is followed and a stale one is never used.
2. Identity with VID and PID but no serial number: a port with the same VID and PID matches. Many CH340 adapters report no serial number, so two identical boards are indistinguishable under this rule.
3. Identity with no USB details (a built-in UART or a Bluetooth serial port): match by port name only.
4. If two or more ports match, esl enters Ambiguous, lists the candidates with their port names, and waits for the user to choose. It never picks one silently. In --cli mode it prints the candidates and keeps waiting; -port or a full -match with a serial number resolves it.

### Reconnect rules

1. A read that returns an error ends Connected. esl writes a disconnect marker, closes the port and enters Waiting for device.
2. A read that returns zero bytes with no error is a normal timeout, not a disconnect. The read timeout is fixed at 100 ms, not configurable, so the reader notices stop requests promptly.
3. While waiting, esl polls the enumerator every 250 ms. Polling never opens a port.
4. An open that fails because another program holds the port enters Port busy and retries every second. Any other open error is shown with the operating system’s message and also retried every second.
5. Waiting has no timeout. The user can cancel at any time with Disconnect.
6. Reconnect time is measured from the first enumerator poll that lists a matching port to the moment the port is open with its mode applied. The target is 1 second or less. The time from disconnect to that first listing depends on the board’s reboot and the operating system’s enumeration; esl logs it in the reconnect marker but does not control it.

### Live settings changes

Changing baud rate or framing while connected calls the library’s SetMode. On success esl writes a settings-change marker and saves the new value. On failure the port stays open in its previous mode, the control reverts to the previous value, the status bar shows the operating system’s error, and nothing is saved. A failed SetMode never closes the port.

### DTR and RTS

Asserted means the line is logically on (SetDTR(true)); on a USB to UART bridge the physical pin goes low when asserted. On the common ESP32 auto-reset circuit, asserting RTS alone holds EN low (chip in reset), asserting DTR alone pulls GPIO0 low (boot mode select), and asserting both or neither leaves the chip running. This mapping is adapter and board dependent; boards on their native USB port (ESP32-C3, C6, S3) implement reset inside the USB peripheral and may respond differently. Each board in the test matrix is checked against the table below.

| Action | Line sequence |
| --- | --- |
| Open: Hold low (default) | Open with InitialStatusBits set to DTR off, RTS off. No reset. |
| Open: Reset on connect | Open with both off, then RTS on for 100 ms, then RTS off. |
| Open: Assert both | Open with InitialStatusBits set to DTR on, RTS on. For firmware that only sends while DTR is on, which some native USB CDC stacks do. |
| Reset button | DTR off, RTS on for 100 ms, RTS off. |
| Boot button | DTR off and RTS on for 100 ms; then DTR on and RTS off for 50 ms; then DTR off. This is esptool’s classic sequence. |

InitialStatusBits is always set: when it is left empty, go.bug.st/serial asserts both lines on open. The manual DTR and RTS toggles (PC-8) start in the state the open policy sets. The Reset and Boot buttons override the lines while they run, then restore the toggle state.

### Release for flashing

Release closes the port and enters Released so esptool or the Arduino IDE can upload. Windows opens serial ports exclusively, so probing a released port by opening it could make the flasher fail with “port busy”. esl therefore offers three resume triggers, chosen in settings:

| Trigger | How it works | Default |
| --- | --- | --- |
| Manual | The user presses Connect (or Ctrl+K) after the upload | On for every board |
| Re-enumeration | esl watches the enumerator without opening anything. When the device disappears and reappears, which a native USB board does when the flasher resets it, esl waits 2 s and reconnects | On for native USB boards |
| Timed probe | After a grace period (default 15 s, counted from the Release press), esl tries to open the port once a second. It reconnects after three probes in a row succeed. A flasher started during a probe may report the port busy | Off |

Released has no timeout. Disconnect cancels it.

## Functional requirements

All requirements below are in v1 unless marked otherwise. IDs are for referencing in issues and commits.

### Port and connection

| ID | Requirement |
| --- | --- |
| PC-1 | List available ports with name, description, VID:PID and USB serial number. Refresh on demand, and every 2 s while disconnected. |
| PC-2 | Baud rate from a preset list (300 to 2000000) or a custom whole number from 50 to 4000000. Default 115200. A value the driver rejects follows the SetMode failure rule. |
| PC-3 | Data bits (5 to 8), parity (none, even, odd, mark, space) and stop bits (1, 1.5, 2) in an advanced panel. Default 8N1. |
| PC-4 | One Connect and Disconnect toggle. |
| PC-5 | Auto reconnect on by default, with a toggle to turn it off. When it is off, a read error writes a disconnect marker, closes the port and returns to Idle; logging stays on. |
| PC-6 | Baud and framing changes apply live while connected, with the failure rule in Live settings changes. |
| PC-7 | Open policy for DTR and RTS: Hold low (default), Reset on connect, or Assert both. |
| PC-8 | Manual DTR and RTS toggles that show and set each line’s current state. They start in the state the open policy sets. |
| PC-9 | Reset and Boot buttons using the sequences in the DTR and RTS table, restoring the toggle state afterwards. |
| PC-10 | Release for flashing, with the resume triggers in Release for flashing. |
| PC-11 | When the state is Ambiguous, a picker lists the matching ports and connects to the one chosen. |
| PC-12 | Connection type (native USB, converter or other) classified from the VID, shown in the port list and status bar, with a manual override that is saved with the device identity. The override never changes how the device is matched. It sets the default resume trigger. |
| PC-13 | Reset line setting: RTS (default) or DTR. With DTR, the Reset button pulses DTR for 100 ms and the Boot button is disabled. |

### Logging

| ID | Requirement |
| --- | --- |
| LG-1 | Logging is a separate toggle from the connection, on by default. Turning it on opens a new file from the template (the if-exists rule applies). Turning it off flushes the assembler’s pending partial line, writes every spooled line, adds a logging-stopped marker with the counters and closes the file. Bytes still inside the operating system’s driver have not been received yet and are not included. Markers are logged even while disconnected. |
| LG-2 | Folder picker (default: a logs folder beside the executable) and a filename template field with a live preview of the resulting name. |
| LG-3 | Rename the current file. The new name is checked before anything closes; an invalid or existing name is rejected and logging continues unchanged. A valid rename is a file boundary operation. |
| LG-4 | New file without disconnecting, from the template or a name typed in at that moment. It is a file boundary operation. |
| LG-5 | Every line in the file carries a host timestamp, whether or not timestamps are shown on screen. |
| LG-6 | Write and sync timing as in Durability and data loss. |
| LG-7 | Rotation by size (default 50 MB) and optionally at local midnight, named by the naming algorithm. Rotation is a file boundary operation. |
| LG-8 | If the target name exists: add a numeric suffix (default) or append to the existing file. No mode ever overwrites a file. |
| LG-9 | Markers for connect, disconnect, reconnect, release, resume, settings change, detected reset, file boundaries, logger errors and data loss. |
| LG-10 | Insert note: the user types a note and it is written as a marker line. |
| LG-11 | Logger error state on any open, write, sync or rename failure, as in Durability and data loss. |
| LG-12 | Raw capture, off by default: a .bin file of exactly the received bytes, paired with the text log and sharing its boundaries, syncs and errors, as defined in Raw capture. It is the only byte-exact record; the text log normalises line endings. |

### Display

| ID | Requirement |
| --- | --- |
| DS-1 | Scrollback of 20,000 lines by default, adjustable. Older lines leave the screen but stay in the file. Each line keeps its raw bytes as well as its text, for hex view. |
| DS-2 | Autoscroll that pauses when the user scrolls up, with a Jump to latest button. |
| DS-3 | Show or hide timestamps on screen. |
| DS-4 | Filter showing only matching lines. Plain text by default, case-insensitive. A regex toggle switches to Go regular expression (RE2) syntax, case-sensitive unless the pattern starts with (?i). An invalid pattern outlines the field in red and leaves the view unfiltered. The filter affects the screen only. |
| DS-5 | Highlight rules: an ordered list of pattern and colour pairs; the first rule that matches colours the whole line. Defaults: lines starting E ( red, W ( amber, then any line containing ERROR red or WARN amber. |
| DS-6 | Search with next, previous and a match count, using the same plain or regex rules as the filter. Search covers the scrollback only, not the file, and wraps at either end with a notice. |
| DS-7 | Hex view of the raw bytes for the lines in the scrollback: 16 bytes per row, an offset column counted from the start of each line, and an ASCII column showing a dot for non-printable bytes. Filter and search stay text-based. |
| DS-8 | ANSI colour codes from ESP-IDF logs are rendered on screen and stripped from the file by default. |
| DS-9 | Clear screen, which never touches the log file. |
| DS-10 | Status bar with connection state, logger state, port, baud, bytes and lines received, resets seen, current log file name and size, and session duration. |

### Sending

| ID | Requirement |
| --- | --- |
| SD-1 | Input line that sends on Enter, with a line ending selector: none, LF, CR or CRLF. Sending is disabled unless the state is Connected. |
| SD-2 | Command history with up and down arrows, 50 entries, kept between sessions. |
| SD-3 | Sent lines appear on screen and in the log with a > prefix. |

### Reset detection

| ID | Requirement |
| --- | --- |
| RD-1 | A received line is a reset banner when it starts with rst:0x followed by hex digits and is at most 120 characters long. Text elsewhere in a line never counts. |
| RD-2 | The reset reason is the text inside the first parentheses after the code, for example SW\_CPU\_RESET, and must be 1 to 40 characters of capital letters, digits and underscores; anything else counts as no reason. With no parentheses the reason is “code 0x” plus the digits. esl writes a reset marker with the reason. |
| RD-3 | Count resets per session and show the count in the status bar. |
| RD-4 | Optional setting: start a new log file on every detected reset. Off by default. |
| RD-5 | Unit tests use banners captured from each supported family (ESP32, S2, S3, C3, C6), including false-positive cases such as an application printing rst: mid-line. |

### Settings and headless mode

| ID | Requirement |
| --- | --- |
| ST-1 | Remember the last device identity, serial settings, DTR and RTS policy, resume trigger, log folder, filename template, highlight rules and window size. |
| ST-2 | esl.json carries a version number. On load esl validates it: unknown keys are ignored, missing keys take defaults, and older versions are migrated forward in code. |
| ST-3 | Writes are atomic: write esl.json.tmp, sync it, then rename it over esl.json. |
| ST-4 | A file that fails to parse is renamed to esl.json.bad with a timestamp, defaults are loaded, and a banner says so. |
| ST-5 | One instance per settings file, enforced by an operating system lock on esl.lock (LockFileEx on Windows, flock on macOS and Linux). The operating system releases the lock when the process exits or crashes, so a stale lock cannot occur; the file holds the owner’s process ID for the notice only. A second instance runs with the settings read-only, never saves, and shows a notice. -list takes no lock. |
| ST-6 | Precedence: command-line flags, then esl.json, then built-in defaults. A --cli run never writes esl.json. |
| ST-7 | esl --cli runs until Ctrl+C, then flushes the pending partial line, writes every spooled line it can, closes the file, prints the counters and exits. Exactly one exit code applies, checked in this order: 1 if flags or settings are invalid (checked first, before anything else); 3 if the log folder cannot be written (checked next). Both are decided before the port opens, so neither can coincide with data loss. After a run, the code is 4 if esl dropped data or the logger was in Logger error at any point, and 0 otherwise. |

## User interface layout

The window is one screen with five horizontal bands and no tabs or dialogs in normal use. The default size is 1000 by 680 px, and the layout stays usable down to 720 by 480 px. Light and dark themes follow the system setting.

| Band | Contents |
| --- | --- |
| Connection bar | Port dropdown with refresh, baud dropdown with custom entry, Connect toggle, auto reconnect toggle, DTR and RTS open policy, manual DTR and RTS toggles, Reset, Boot and Release buttons, an Advanced button for framing |
| Log bar | Logging toggle, folder button, filename template field with live preview, Rename, New file, Insert note |
| Console | Monospace text area with the received lines, timestamps column (toggle), filter field, search, hex toggle, Clear, Jump to latest |
| Send bar | Input line, line ending selector, Send button |
| Status bar | State with a colour dot, port and VID:PID, baud, bytes and lines received, resets seen, log file name and size, session duration |

The console renders only the rows in view (virtual scrolling), so a 20,000-line scrollback stays fast. Keyboard shortcuts: Ctrl+K connect or disconnect, Ctrl+L clear screen, Ctrl+F search, Ctrl+N new log file, Ctrl+R reset device, End jump to latest.

## Log file format and naming

Log files are UTF-8 text, one received line per file line, each with a host timestamp and a one-character kind prefix. The rules below are exact so another program can read a log back into the text the board sent.

### File header

Each file starts with header lines beginning with #:

```
# esl 1.0.0
# started 2026-12-19 14:03:22.481 +00:00
# port COM5  usb 303A:1001  serial 48:CA:43:xx:xx:xx
# settings 115200 8N1  dtr/rts hold-low  timestamps local
# raw esp32_2026-12-19_140322.bin
```

### Line format

```
2026-12-19 14:03:22.481 | I (312) wifi: connected to AP
2026-12-19 14:03:22.731 | Enter command> 
2026-12-19 14:03:24.090 + status ok
2026-12-19 14:03:25.002 # --- disconnected (read error) ---
2026-12-19 14:03:26.118 # --- reconnected COM5 (303A:1001) after 1.1 s ---
2026-12-19 14:03:26.140 # --- reset detected: SW_CPU_RESET ---
2026-12-19 14:03:30.511 > status
2026-12-19 14:03:41.000 # note: changed sensor wiring
```

| Prefix | Meaning |
| --- | --- |
| \| | A received line |
| + | The rest of a received line whose start was already written (after a partial flush or a split long line) |
| # | A marker or note from esl |
| > | A line the user sent |

Local timestamps use the form 2026-12-19 14:03:22.481, the PC’s local time with millisecond precision and no offset on each line; the offset is in the header. If the offset changes during a run (a daylight saving change), esl writes a # timezone marker with the new offset. UTC mode uses RFC 3339 with a Z suffix: 2026-12-19T14:03:22.481Z. Timestamps come from the wall clock; if it jumps backwards by more than one second (a clock correction), esl writes a marker with the size of the jump and does not alter later timestamps.

### Line assembly

The assembler keeps its state across reads, so a line, a CRLF pair, an escape sequence or a UTF-8 character split between two reads is handled the same as one that arrives whole.

1. LF ends a line.
2. CR followed by LF ends a line and the CR is dropped. After a CR the assembler waits for the next byte: if it is LF the pair is one ending; any other byte means the CR ended the line on its own; if no byte arrives within 250 ms, the CR ends the line.
3. Partial flush: when 250 ms pass with no new byte and a line has started, the pending bytes are written as a | line and the line stays open. Bytes that arrive later are written as + lines until a line ending arrives.
4. Long lines: a line is split once it holds 4096 bytes. The split falls after the last complete UTF-8 character within those 4096 bytes, so a character that crosses the limit moves whole to the + line and the | line holds 4093 to 4096 bytes. Invalid bytes count as one-byte units, so a run of them splits at exactly 4096. A pending ANSI sequence is never split: its bytes, up to 64, wait until it completes or is abandoned, so one entry carries at most 4160 raw bytes. The rest continues as a + line.
5. Each | or + line is timestamped with the arrival time of its first byte.
6. ANSI handling for the file (on by default): CSI sequences (ESC \[ through a final byte from 0x40 to 0x7E) and OSC sequences (ESC \] through BEL or ESC \\) are removed. The parser keeps its state across reads, splits and file boundaries. Stripped bytes go to no file. A sequence still unfinished after 64 bytes is abandoned and its bytes are escaped into whichever file is open at that moment. The screen keeps the sequences and renders their colours.
7. UTF-8 is decoded by a streaming decoder that carries up to three bytes of an unfinished character across reads, partial flushes, splits and file boundaries. Only a real line ending (LF, CR, or the CR timeout) cuts an unfinished character off, and its bytes are then escaped. Every byte that is not part of a valid character (a stray continuation byte, an overlong form, a surrogate, or a value above U+10FFFF) is written as \\xNN with uppercase hex, one escape per byte.
8. Control bytes other than TAB that remain after ANSI handling (0x00 to 0x1F and 0x7F) are written as \\xNN.
9. A backslash in received text is written as \\\\, so escapes in the file are never ambiguous.
10. The closing marker of each file carries the counters.

### Reading the log back

A | line starts a new logical line, and each + line appends to the line before it with nothing in between. Reversing the \\xNN and \\\\ escapes gives the original bytes of each line. The end of each logical line stands for one line ending, but the text log does not record which kind (LF, CRLF or lone CR), and it omits stripped ANSI bytes. The text log therefore reproduces the received text with line endings normalised; the raw capture file (LG-12) is the only byte-exact record.

### Raw capture

With raw capture on (LG-12 or -raw), esl writes every received byte, unchanged and in order, to a .bin file paired with the text log.

- Content: only bytes received from the port. No header, markers, timestamps or sent lines are added; ANSI sequences and line endings are kept. Joining a session’s .bin files in order gives the received stream exactly, less any bytes the loss markers report as dropped, and less the abandoned and possibly unconfirmed tail of any .bin file given up in a raw cutover.
- Naming: the same base and suffix as its text file, with .bin in place of .log or .txt. The pair is named together (naming step 8).
- Finding events: while raw capture is on, the text header names its .bin file and every marker in the text log carries raw@N. N is the logical handoff offset: the number of bytes handed to the operating system for the current .bin file since it was opened, plus its size at opening (so in append mode N starts at the existing file’s size). In normal running N equals the file’s size; after a failed write or sync the file on disk may be shorter than N. raw@M, where a marker gives it, is the last offset confirmed by a successful sync. With raw capture off, markers carry no raw@N.
- One stream, shared fate: both files are written from the same spool entries and share boundaries, syncs and errors. A failure on either file pauses both, so they never drift apart, and raw capture never stops silently.
- Turning raw capture on or off is a file boundary operation, so each text file has one .bin partner for its whole length or none. Turning it off is allowed during Logger error; when the .bin file is the one failing, it follows the raw cutover below instead of the normal boundary steps.

### Raw cutover during a .bin failure

The normal boundary steps sync and close both files, which cannot complete while the .bin file is failing. Turning raw capture off while the logger is in Logger error because of the .bin file therefore runs a cutover that gives up on the .bin file and keeps the text log going:

1. The writer stops retrying the .bin file at once. The batch it was stuck on is finished in the text file only, continuing from the text write position. The cutover point is the end of that batch; entries queued behind it keep their order and go to the new text file.
2. The .bin file is abandoned: its handle is closed with any error ignored, and it is not synced, renamed or written again. It stays on disk as it is, possibly shorter than its text partner.
3. The old text file gets a closing marker stating that raw capture was abandoned, the .bin file’s name, raw@N (bytes handed to the operating system for it), raw@M (bytes confirmed by its last successful sync), K, the received bytes in this text file that were never handed to the operating system for the .bin file, and U = N - M, the bytes handed over but never confirmed by a sync, which may or may not be on disk. The text file is then synced and closed.
4. A new text file opens through the naming algorithm with no .bin partner. Its header says raw capture is off and names the previous file.
5. K is added to bytesRawAbandoned and U to bytesRawUnconfirmed. Nothing is dropped: all of these bytes are in the text log. U is reported as possibly missing from the .bin file, never as missing, since after a failed write or close esl cannot know what reached the disk.
6. If the text file is failing too, the text steps (3 and 4) retry as a normal boundary, resuming at the first unfinished step. The abandoned .bin file is never retried.
7. Logger error clears once the new text file accepts writes. Turning raw capture back on later is a normal boundary that opens a new pair.

### File boundaries

Rename, new file and rotation are file boundary operations. All of them run inside the log writer, the only code that touches the file, and follow the same steps:

1. The request enters the writer’s queue behind the lines already received. Every line received before the request goes to the old file; every later line goes to the new one.
2. A pending partial line is written to the old file as a | line; its remaining bytes go to the new file as a + line.
3. The writer adds a closing marker naming the next file and the reason, writes both files, syncs the .bin file and then the text file, and closes both.
4. For a rename, the closed file is renamed. Otherwise the next name comes from the naming algorithm.
5. The writer opens the new file, writes its header and a marker naming the previous file.
6. If any step fails, the logger enters Logger error with the incoming lines held in the spool, and the old file is left in place.

The reader never waits for the writer, so no byte is read late or dropped while a boundary is in progress.

### Boundary failures

The assembler sits upstream of the spool and is unaffected by a failure; data keeps arriving and waits in the spool.

Each boundary runs as the numbered steps above, and esl records which steps have finished. A retry resumes at the first unfinished step, so the closing marker is written once, a closed file is not closed again, and nothing is written twice. With raw capture on, every step applies to the text file and the .bin file together.

- Failure while finishing the old files (closing marker, sync or close): the logger enters Logger error and the step is retried every 2 s, with later lines waiting behind it.
- Renames use the operating system’s own rename (MoveFileEx on Windows, rename on macOS and Linux), never copy and delete. If a rename fails after closing, esl renames back anything already renamed in the pair, reopens the old files under their old names in append mode, writes a marker giving the reason, tells the user, and carries on. A failed rename is not retried.
- If the undo or the reopen also fails, the logger enters Logger error with the files closed under whatever names they now have, which the banner lists. Nothing is written to them again: on recovery esl opens a new pair through the naming algorithm and the waiting lines go there.
- Failure to open the new files (New file, rotation, raw on): the logger enters Logger error and retries every 2 s. A half-opened pair is closed and both are retried together, so a text file never runs without its .bin partner.
- Only the boundary at the head of the spool can be in progress. Later requests wait behind it in order. A New file request merges into a pending one, and a rotation that falls due while another is pending merges into it.

### Filename template

The default template is `{label}_{date}_{time}.log`, where label defaults to esp32.

| Token | Expands to | Example |
| --- | --- | --- |
| {label} | Free text the user sets per project | flowmeter |
| {date} | Local date when the file starts | 2026-12-19 |
| {time} | Local time when the file starts | 140322 |
| {port} | Port name | COM5, ttyUSB0 |
| {baud} | Current baud rate | 115200 |
| {vidpid} | USB VID and PID | 303A-1001 |
| {n} | Session counter | 3 |

### Naming algorithm

1. Expand the template.
2. Normalise to Unicode NFC.
3. Replace path separators (/ and \\), the characters : \* ? “ < > | and control characters with an underscore, so the result can never leave the chosen folder.
4. Remove trailing dots and spaces.
5. Extension: if the name does not end in .log or .txt, add .log. The base is the name without that extension.
6. A base that matches a reserved Windows device name (CON, PRN, AUX, NUL, COM1 to COM9, LPT1 to LPT9), in any letter case, gets a leading underscore. An empty base becomes esl.
7. Cut the base to 120 Unicode code points.
8. If-exists rule: in suffix mode (default), use the first free name of base.log, base\_1.log, base\_2.log and so on. In append mode, append to the existing file after a new header that records the starting raw offset. With raw capture on, esl appends only when both the text file and its .bin partner exist; if only one exists, it treats the name as taken and uses the suffix rule for a fresh pair, with a notice. The two files’ sizes are not compared, since they differ by design. Neither mode overwrites. With raw capture on, the text and .bin files are named as a pair: a suffix is free only when neither name exists. Existence is checked through the file system itself, so its own rules on letter case and Unicode forms decide what counts as the same name.
9. Size rotation adds \_part2, \_part3 and so on to the current base, then applies step 8.
10. Midnight rotation expands the template again (so {date} changes) and restarts the part count.
11. When size and midnight rotation fall due together, esl rotates once and names both reasons in the marker.
12. A user rename sets a new base through steps 2 to 8 and restarts the part count.
13. {n} starts at 1 when esl starts and goes up by one for each new file from New file, logging turned on, or a reset-triggered file. Rotation and rename do not change it.

## Configuration and command-line flags

Settings live in esl.json and logs go to a logs folder, both beside the executable, so the tool is portable: copy the folder to another PC or a USB stick and everything moves together. Relative paths in the file resolve against that folder.

### Settings location by platform

| Platform | Portable location | Fallback when that folder cannot be written |
| --- | --- | --- |
| Windows | Folder holding esl.exe | %AppData%\\esl |
| macOS | Folder holding esl.app (the bundle itself is never modified, since that would break its signature) | \~/Library/Application Support/esl |
| Linux | Folder holding the esl binary | \~/.config/esl |

When esl uses the fallback it says so in the status bar. Loading, validation, atomic saving, corruption recovery, locking and precedence follow ST-2 to ST-6.

### Settings file

```json
{
  "version": 1,
  "device": { "port": "COM5", "vid": "303A", "pid": "1001", "serial": "48:CA:43:xx:xx:xx" },
  "serial": { "baud": 115200, "dataBits": 8, "parity": "none", "stopBits": 1, "openPolicy": "hold-low", "resetLine": "rts", "type": "auto" },
  "reconnect": { "enabled": true, "pollMs": 250, "resume": "auto", "probeGraceSec": 15 },
  "log": { "enabled": true, "folder": "logs", "template": "{label}_{date}_{time}.log", "label": "esp32",
           "ifExists": "suffix", "rotateMB": 50, "rotateDaily": false, "newFileOnReset": false,
           "stripAnsi": true, "utc": false, "syncMs": 1000, "spoolMB": 64, "raw": false },
  "display": { "scrollback": 20000, "showTimestamps": true, "highlights": [ { "match": "^E \\(", "color": "red" } ] },
  "send": { "lineEnding": "crlf", "history": [] }
}
```

### Allowed values

| Key | Allowed | Default |
| --- | --- | --- |
| serial.baud | 50 to 4000000 | 115200 |
| serial.dataBits | 5 to 8 | 8 |
| serial.parity | none, even, odd, mark, space | none |
| serial.stopBits | 1, 1.5, 2 | 1 |
| serial.openPolicy | hold-low, reset, assert-both | hold-low |
| serial.resetLine | rts, dtr | rts |
| serial.type | auto, native, converter, other | auto |
| reconnect.pollMs | 100 to 2000 | 250 |
| reconnect.resume | auto, manual, re-enumeration, probe | auto (by connection type) |
| reconnect.probeGraceSec | 5 to 300 | 15 |
| log.ifExists | suffix, append | suffix |
| log.rotateMB | 1 to 4096 | 50 |
| log.syncMs | 250 to 10000 | 1000 |
| log.spoolMB | 8 to 1024 | 64 |
| display.scrollback | 1000 to 200000 | 20000 |
| send.lineEnding | none, lf, cr, crlf | crlf |

A value outside its range is replaced by its default, with a notice naming the key; the rest of the file still loads. Only a file that fails to parse is set aside under ST-4.

| Key | Allowed | Default |
| --- | --- | --- |
| reconnect.enabled, log.enabled, log.stripAnsi, display.showTimestamps | true or false | true |
| log.rotateDaily, log.utc, log.newFileOnReset, log.raw | true or false | false |
| log.folder | A path, relative to the executable’s folder or absolute; created if missing; the fallback applies if it cannot be written | logs |
| log.template | 1 to 200 characters, cleaned by the naming algorithm | `{label}_{date}_{time}.log` |
| log.label | 0 to 40 characters, cleaned by the naming algorithm | esp32 |
| display.highlights | Up to 50 rules; each match a valid RE2 pattern of at most 200 characters, each color one of red, amber, green, blue, purple, gray | The defaults in DS-5 |
| send.history | Up to 50 entries of at most 1024 characters | Empty |
| device | Written by esl; ignored if malformed | None |
| version | Whole number; 1 for this spec | 1 |

An invalid highlight rule is dropped on its own, with a notice; the other rules load.

### Command-line flags

Headless mode starts with --cli. Every serial, reconnect and log setting has a flag; display and send settings do not apply in headless mode. Settings not given as flags come from esl.json.

| Flag | Meaning | Example |
| --- | --- | --- |
| --cli | Run headless | --cli |
| -list | Print ports with VID:PID and serial number, then exit | -list |
| -config | Use another settings file | -config D:/bench/esl.json |
| -port | Port name to open | -port COM5 |
| -match | Device identity to follow (VID:PID or VID:PID:serial) | -match 303A:1001 |
| -baud | Baud rate | -baud 921600 |
| -framing | Data bits, parity, stop bits | -framing 8N1 |
| -open-policy | hold-low, reset or assert-both | -open-policy reset |
| -reconnect | Follow the device across disconnects (default true) | -reconnect=false |
| -resume | manual, re-enumeration or probe | -resume probe |
| -log | Write a log file (default true) | -log=false |
| -out | Log folder | -out D:/logs |
| -name | Filename template | -name flow-{date}-{time}.log |
| -label | Value for {label} | -label pump |
| -if-exists | suffix or append | -if-exists append |
| -rotate | Rotate size in MB | -rotate 100 |
| -rotate-daily | Also rotate at local midnight | -rotate-daily |
| -new-file-on-reset | Start a new file on each detected reset | -new-file-on-reset |
| -utc | UTC timestamps | -utc |
| -keep-ansi | Keep ANSI sequences in the file | -keep-ansi |
| -sync-ms | Sync interval in milliseconds | -sync-ms 250 |
| -quiet | Write to the file only, nothing to the terminal | -quiet |
| -type | auto, native or converter | -type native |
| -reset-line | rts or dtr | -reset-line dtr |
| -spool-mb | Spool limit in MB (8 to 1024) | -spool-mb 256 |
| -raw | Also write the raw .bin capture | -raw |

Example: `esl --cli -match 303A:1001 -baud 115200 -out D:/logs -name flow-{date}-{time}.log`

## Non-functional requirements

esl accounts for every byte it reads: each one reaches the log or is counted as dropped and reported. The figures in the targets table are measured in testing, not guaranteed in advance.

### Scope of the guarantee

The guarantee covers bytes the operating system delivers to esl while it is Connected. Two kinds of loss sit outside it. Bytes the board sends while its port does not exist on the PC never arrive. Bytes the driver discards before esl reads them cannot be counted, because go.bug.st/serial does not expose driver overrun counts; esl reads continuously so this does not happen in normal use. Every loss figure esl shows or logs is therefore loss inside esl, and is labelled “dropped by esl”.

### The spool

The spool is the single queue between the line assembler and the log writer. Its entries are data entries (a | or + line, each carrying the raw bytes consumed to produce it), markers, sent lines and file boundary requests, in arrival order. Markers, sent lines and boundary requests carry no received bytes and are never dropped. Every received byte belongs to exactly one entry, so the held lines a banner reports are the data entries in the spool. Bytes still inside the assembler (an unfinished line, a pending CR, an unfinished ANSI sequence or UTF-8 character) are not in the spool and count as in flight.

The spool limit is counted in the raw bytes its entries carry: 64 MB by default (about ten minutes at 921600 baud), adjustable from 8 to 1024 MB with spoolMB or -spool-mb. When a new entry would pass the limit, esl drops the oldest data entries whole, never markers or boundary requests, so the text log and the raw file lose exactly the same bytes. The loss marker is written ahead of the next entry that reaches the file and gives the dropped bytes and lines. If that entry is a + line whose start was dropped, the marker says so, so a reader never joins it to the line above.

The UI queue is separate and bounded at 2,000 lines, sent to the screen in batches 20 times a second. When it is full, lines are skipped on screen only, with a “lines not shown” notice.

A disk-backed spool was considered and rejected: when the log disk fails, a spool on the same disk usually fails with it.

### Counters

| Counter | Counts |
| --- | --- |
| bytesRead | Received bytes returned by the port |
| bytesAccountedText | Received bytes in data entries written to the text log. This is accounting, not file size: it includes bytes that appear as escapes and bytes stripped as ANSI sequences |
| bytesToRaw | Received bytes handed to the operating system for the .bin file. It matches the file size unless a write or sync failed |
| bytesDropped | Received bytes in data entries dropped from the spool |
| bytesInFlight | Received bytes in the assembler or the spool |
| bytesEscaped | Received bytes that appear in the text log as \\xNN escapes (part of bytesAccountedText) |
| bytesStripped | Received bytes removed as ANSI sequences (part of bytesAccountedText) |
| textFileBytes | Bytes physically written to the text file, including timestamps, prefixes, markers and sent lines |
| bytesSent | Bytes sent to the board; never part of the received counters, and never written to the .bin file |
| linesRead, linesAccountedText, linesDropped | The same as the byte counters, counted in data entries |
| bytesRawAbandoned | Received bytes in the text log that were never handed to the operating system for a .bin file abandoned in a raw cutover |
| bytesRawUnconfirmed | Received bytes handed to the operating system for an abandoned .bin file after its last successful sync (part of bytesToRaw); possibly missing from disk, not known to be |

Each counter is kept at two scopes: the session (since esl or the --cli run started) and the current file pair (reset at every file boundary). Two invariants are checked in tests. On session counters, bytesRead = bytesAccountedText + bytesDropped + bytesInFlight at all times. On current-pair counters with raw capture on, bytesToRaw = bytesAccountedText after every completed batch, since both files are written from the same entries. For a pair whose .bin file was abandoned, bytesToRaw + bytesRawAbandoned = bytesAccountedText. Both sides count handoffs to the operating system, which esl knows exactly; bytesRawUnconfirmed says how much of the .bin file’s tail may not have reached the disk. Each text file’s closing marker carries both scopes and the .bin file’s final size; the status bar tooltip and the --cli exit summary show the session scope.

### Writing and syncing

The log writer takes batches from the spool at least every 50 ms. For each batch it writes the text file, then the .bin file when raw capture is on, and keeps a separate write cursor for each file: how many bytes of the batch that file has accepted. A batch is complete only when both cursors reach its end. A short write counts as a write failure, and each retry continues that file from its own cursor, so neither file gets bytes twice or misses any. The cursors live in memory only; after a process kill, the last batch can differ between the two files, which is within the crash exposure below.

Every second by default (adjustable from 250 ms to 10 s) esl syncs the .bin file, then the text file, and a sync cycle succeeds only when both do. Syncing the .bin file first means a text marker that has reached the disk never points at raw bytes that have not. One second keeps wear and stalls low on the USB sticks a portable tool often runs from.

A failed sync on either file is treated as possible data loss on both. esl closes both files, reopens them in append mode, and writes a text marker giving the time of the last successful sync cycle and the raw offset at that time. No new header is written; the files continue as the same pair. It never retries a sync on the same file handle, because on some systems a repeated sync after a failure reports success without writing the data.

### Exposure by failure

| Failure | What can be missing from disk |
| --- | --- |
| esl crashes or is killed | Lines not yet written: the assembler’s pending partial line (up to 250 ms of bytes) and the spool’s unwritten tail (up to 50 ms), for the text and .bin files alike. Written lines survive in the operating system’s cache |
| Power loss or operating system crash | Everything since the last successful sync, plus the above, and only if the file system and drive honour sync requests. Removable drives and FAT or exFAT volumes may not, so this is measured per medium |
| Disk full, folder removed, permission lost | Nothing until the spool fills; then the oldest data lines, counted |

### Logger error

On any open, write, sync or rename failure, on the text file or the .bin file, the logger enters Logger error and pauses writes to both. The banner names the file that failed. The error is reported at once outside the file, since the file may be what is failing: a red status bar and banner in the desktop app, standard error in --cli mode. The error marker in the file is written only after recovery, with the start and end times. esl retries every 2 s; on recovery it writes the held lines, then a marker with the held and dropped counts. The logger never claims a complete log while it is in Logger error.

### Targets

| Area | Target |
| --- | --- |
| Throughput | Continuous 921600 baud (about 92 KB/s) for 1 hour with zero dropped bytes |
| Screen latency | A received line appears on screen within 100 ms |
| Reconnect | 1 s or less from the first poll that lists the device to the port open with its mode applied |
| Crash loss | Measured for each row of Exposure by failure: process kill, power loss with an internal SSD, power loss with a USB stick |
| Startup | Window usable within 1 s on a mid-range laptop |
| Desktop binary size | Under 15 MB (estimate; record the real figure from the first release build) |
| Headless mode | Same executable; starts without creating a window or webview |
| Memory | Record idle and streaming figures, including the WebView2 processes and a full spool; investigate anything above 200 MB plus the spool limit |
| Soak | 24 hours of continuous logging with periodic resets and no growth in memory |
| Install | Portable: esl, esl.json and the logs folder sit together and need no admin rights; an installer is optional |

## Testing and acceptance criteria

v1 ships when every acceptance check below passes on Windows with real boards. Unit tests cover the core package without a window or hardware; hardware tests cover what virtual ports cannot.

### Unit tests

The core package takes an injected clock, so every test is repeatable. Table-driven tests cover:

- The line assembler: CRLF, a lone CR, CR as the last byte of a read, lines split across reads, the 250 ms partial flush, the 4096-byte split falling inside a UTF-8 character, inside an ANSI sequence, or in a run of invalid bytes (each with its exact expected output), ANSI sequences split across reads, UTF-8 characters split across reads, and every invalid UTF-8 case listed in Line assembly, with the counter invariant checked after every case.
- The naming algorithm: every token, path separators and .. in the template, reserved Windows names, the 120-character limit, the if-exists suffixes, part numbering, and size and midnight rotation falling due together.
- File boundary operations, checked against a fake file system that can fail on open, write, sync or rename, on the text file, the .bin file or both, with every retry checked for duplicated or missing bytes. This includes a raw cutover while the .bin file keeps failing, with and without the text file failing at the same time.
- Reset banners captured from each supported family, plus false positives.
- Device identity matching, including a missing serial number and two matching ports.
- The connection state machine, driven by a fake port and a fake enumerator that can vanish, reappear, report busy or return errors on cue.
- Settings: version migration, unknown and missing keys, corrupt files, and the lock file.

### Integration tests

Virtual serial pairs (socat pseudo-terminals on Linux, com0com on Windows) carry generated data at 921600 baud with raw capture on. The .bin file must equal the bytes sent, exactly. The text log, read back with the rules in Reading the log back, must equal the sent text with line endings normalised to LF. Fixtures include partial lines, a CR at a read boundary, multibyte characters and ANSI sequences at the 4096-byte split and across file boundaries, invalid UTF-8 and backslashes. Virtual pairs cannot model USB identity, COM renumbering or re-enumeration, so those are covered on hardware.

After every split, ANSI strip, escape, rename, rotation and Ctrl+C stop in these runs, the test recomputes the counters from the files themselves and checks them against the closing markers and both invariants.

### Hardware matrix

| Board or adapter | Why it is in the matrix |
| --- | --- |
| ESP32 DevKit with CP2102 | Classic auto-reset circuit; adapter reports a serial number |
| ESP32 board with CH340 | Adapter often reports no serial number; two identical boards test Ambiguous |
| ESP32-C3, C6 or S3 on native USB | Port disappears on reset; reset handled in the USB peripheral |
| Two identical boards with serial numbers | Correct board followed after both are replugged |
| Board with an FTDI FT232R or FT231X | Third converter family; FTDI drivers handle DTR and RTS timing differently |
| Board with a CP2104 or CH9102 | Common on newer DevKits; checks the converter VID classification |
| ESP32-S2 or S3 with a TinyUSB CDC console | Native USB OTG; checks reconnect when download mode changes the PID |
| Arduino Uno style board (DTR reset) | Checks the DTR reset line setting and that Hold low avoids a reset on open |

Each board is checked against every row of the DTR and RTS table, and the results are recorded.

### Acceptance checks: normal operation

- [ ] Connecting with Hold low does not reset a CP2102 or CH340 board.
- [ ] Pressing EN 20 times during a 115200 stream gives 20 reset markers and no missing lines between them.
- [ ] A native USB board calling esp\_restart() every 10 s for 1 hour is followed with no user action.
- [ ] On Windows, moving a board to another USB socket so it gets a new COM number reconnects within the reconnect target.
- [ ] Release, an upload from the Arduino IDE or esptool, then the Re-enumeration trigger captures the first boot banner after the upload on a native USB board.
- [ ] A 1-hour run at 921600 baud parses back to exactly the bytes sent.
- [ ] Rename, New file and size rotation during a fast stream lose no bytes across the boundary.
- [ ] The 24-hour soak test shows no memory growth.

### Acceptance checks: failure modes

- [ ] Disk fills during a run: Logger error shows within 2 s; after space is freed, the held lines are written with a marker, and nothing is dropped if the spool did not fill.
- [ ] The disk stalls long enough to overflow a small spool (8 MB): the dropped counters match the bytes and lines removed exactly, the loss marker appears once writing resumes, and both invariants hold.
- [ ] A USB stick holding the log is pulled mid-run and put back: Logger error shows, both files are reopened in append mode after recovery, and the sync-failure marker is present.
- [ ] With raw capture on, only the .bin file is made unwritable mid-run: the banner names the .bin file, both files pause, and after recovery the two files agree with the counters.
- [ ] The same with only the text file failing.
- [ ] With raw capture on, the .bin file is made permanently unwritable mid-run and the user turns raw capture off: Logger error clears within 2 s; the old text file ends with the cutover marker giving N, M, K and U; K equals bytesRawAbandoned, U equals N - M and bytesRawUnconfirmed, and N + K equals the pair’s bytesAccountedText; the new text file has no .bin partner; and the text files together hold every received line, with nothing dropped. The .bin file’s contents on disk are not checked, since after a persistent failure they cannot be known.
- [ ] A failure injected during the second file’s write of a batch, followed by killing esl before recovery: both files are readable and differ by at most that last batch.
- [ ] A rename where the second rename and then the undo both fail: Logger error lists the actual file names, nothing more is written to those files, and recovery opens a new pair.
- [ ] With raw capture on, the session’s .bin files joined in order equal the bytes sent, less exactly the dropped entries the loss markers report, across renames, rotations and a spool overflow.
- [ ] Log folder not writable at start: the desktop app shows the error and the fallback location; esl --cli exits with code 3.
- [ ] esl --cli stopped after a spool overflow exits with code 4 and prints the counters.
- [ ] Another program holds the port: Port busy shows, and esl connects within 1 s of the port being freed.
- [ ] esl.json is corrupt: esl starts with defaults, keeps the .bad copy and shows a banner. An out-of-range value alone resets only that key.
- [ ] Rename to an existing or invalid name is rejected before the file closes, and logging continues.
- [ ] An invalid custom baud rate leaves the port open at the previous rate with the error shown.
- [ ] Two CH340 boards with no serial number lead to Ambiguous, never a silent choice.
- [ ] Killing esl during a stream, then a hard power-off of the PC, each leave a readable file; the missing data is measured and recorded against Exposure by failure.

## Roadmap for later versions

Later versions build on the same core package, so v1 must keep the reader, logger and UI cleanly separated.

| Version | Additions |
| --- | --- |
| v1.1 | ESP32 crash backtrace decoding through addr2line with a user-supplied ELF file; extraction of key=value or CSV lines into a separate .csv file |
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
- ESP32-S2 and S3 boards using a TinyUSB CDC console may enumerate with a different PID in download mode than in their application. esl reconnects when the application’s identity returns; this is to be confirmed on hardware.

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
