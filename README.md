# embedded-serial-logger

**embedded-serial-logger** (`esl`) is a planned desktop serial monitor and logger for microcontrollers. It is designed for long-running text captures, with automatic reconnect across resets and USB re-enumeration, timestamped logs, and an optional byte-exact `.bin` capture.

> **Project status:** This repository currently contains the product specification, not a working application. The features and build details below describe the plan and are not yet available.

## Planned v1

- Monitor one serial device at a time, including native USB and USB-to-serial adapters.
- Reconnect when a device resets, is unplugged, or receives a new port name.
- Write timestamped text logs with rotation, event markers, and notes.
- Optionally capture the received byte stream to a paired `.bin` file.
- Filter and search the console, inspect received data in hex, and send commands.
- Run either as a desktop app or in headless command-line mode.

See [spec.md](spec.md) for the full requirements, log format, failure handling, and acceptance tests.

## Planned technology and platforms

The specification calls for Go, `go.bug.st/serial` for serial access, Wails v3 for the desktop window, and a TypeScript/CSS frontend built with Vite. Windows 10/11 are the primary targets; macOS and Linux builds are also planned.

## Development

Build and run instructions will be added when the application and its build configuration are in place. The current repository does not yet include an executable or implementation to build.

## License

See [LICENSE](LICENSE).
