# User Settings live in `~/.config/orka`

User Settings live in `~/.config/orka/settings.yaml`, and orka's cache lives in `~/.cache/orka/`. The layout is the same on macOS and Linux, and it is easy to find and to keep in a dotfiles repo. The `ORKA_HOME` environment variable can point orka at another folder, for tests or for a second setup on one machine.

## Considered Options

- **The system's own place**, such as `~/Library/Application Support/orka/` on macOS. Rejected because the path has a space, it is hidden, and it differs between a Mac and a Linux server.
