# embedded-serial-logger

**embedded-serial-logger** (`esl`) is a desktop serial monitor and logger for microcontrollers. It is designed for long-running text captures, with automatic reconnect across resets and USB re-enumeration, timestamped logs, and an optional byte-exact `.bin` capture.

> **Project status:** The desktop app and CLI are working baselines, but the full v1 acceptance criteria in [spec.md](spec.md) are not yet complete.

## Available now

- Refresh and select serial ports from the desktop app.
- Connect, receive serial data, send commands with a selected line ending, and disconnect.
- Configure baud rate, DTR/RTS open policy, reset line, and auto-reconnect.
- Use Reset, Boot, Release, DTR, and RTS controls while connected.
- Write a basic timestamped text log to the `logs` folder beside the executable.
- Run headless logging with `--cli`.

Advanced framing controls, full logging management and recovery, raw capture, remaining settings persistence (such as window and last-device state), automatic release-resume triggers, and some of the specified display and search behavior are still in progress. Release currently requires a manual reconnect after flashing. See [spec.md](spec.md) for requirements and acceptance criteria.

## Technology and platforms

The app uses Go, `go.bug.st/serial` for serial access, Wails v3 for the desktop window, and an embedded HTML/CSS/JavaScript frontend. Windows 10/11 are the primary targets.

## Development
Requirements: Go 1.27+.

Run unit tests:

```sh
go test ./...
```

Build the current implementation:

```sh
go build -o esl.exe ./cmd/esl
```

List ports:

```sh
esl.exe -list
```

Run headless logging:

```sh
esl.exe --cli -port COM5 -baud 115200 -out ./logs
```

## License

See [LICENSE](LICENSE).
