# mihomo-tui

mihomo-tui is a terminal UI and daemon management tool for [mihomo](https://github.com/MetaCubeX/mihomo) (Clash Meta). Built with [rivo/tview](https://github.com/rivo/tview), it targets headless Linux servers: the TUI communicates with an IPC daemon to manage the mihomo process, subscriptions, rules, kernel versions, and networking safely.

[中文文档](README.zh.md)

## Features

- **Proxy Management** — Visual node list with latency sorting, multi-select speed testing, and automatic best-node selection
- **Subscription Pools & Active Takeover** — Import from URL, local file, pasted content, or stdin; the daemon validates and caches subscriptions, preserves the last working version, and supports offline bootstrap
- **Highly Available Subscription Pools** — Ordered failover and merge modes with active-source, cache, health, failure-count, and switch-reason visibility
- **Subscription Usage Metadata** — Parses common `subscription-userinfo` and CDN-prefixed headers, expiry data, and runtime provider metadata
- **Rule Management** — View active rules; enable, disable, edit, reorder, and restore built-in rules; place custom rules before or after built-ins
- **Kernel & Resource Management** — Cached Release list with multi-version download, switch, delete, and progress display; configurable GeoIP / GeoSite download URLs
- **Connection Monitoring** — Real-time active connections, traffic statistics, and connection details
- **Latency Testing** — Batch node latency tests with visual result sorting
- **System Proxy** — One-click toggle for system proxy (HTTP/SOCKS5)
- **TUN Mode** — Support for TUN mode and routing configuration
- **Group/VPN Bypass** — In System Settings, add IP/CIDR/domains to TUN `route-exclude-address` to fix NetBird and similar STUN issues
- **Log Viewer** — Real-time scrolling logs with filtering and pause support
- **systemd Service** — Built-in service install/uninstall with auto-start support
- **Mouse Support** — Clickable buttons, page switching, and node selection via mouse
- **Dynamic Paging** — Automatically adapts form and proxy list pagination when terminal size changes
- **TUN Docker Compatibility** — Fixes Docker container packet routing under TUN mode so host ports remain accessible from containers

## Screenshots

### Dashboard

![Dashboard](docs/home.en.png)

### Proxy Page

![Proxy Page](docs/proxy.en.png)

### Rules Page

![Rules Page](docs/rule.en.png)

### Resource Management

![Resource Management](docs/mihomo_manager.en.png)

## System Requirements

- **Operating System**: Linux (amd64 / arm64 / armv7 / 386)
- **Runtime Mode**: Root privileges required for service installation; TUI client can run as a regular user

## Quick Install

Use the official one-click install script (recommended):

```bash
sudo bash -c "$(curl -fsSL https://raw.githubusercontent.com/WangZhongDian/mihomo-tui/main/scripts/install.sh)"
```

Install a specific version:

```bash
sudo bash -c "$(curl -fsSL https://raw.githubusercontent.com/WangZhongDian/mihomo-tui/main/scripts/install.sh)" -s -- -v v0.3.0
```

After installation, the systemd service will be registered and started automatically.

## Manual Installation

1. Go to the [Releases](https://github.com/WangZhongDian/mihomo-tui/releases) page and download the binary for your architecture
2. Place the executable in your system PATH (e.g., `/usr/local/bin`)
3. Install the systemd service:

```bash
sudo mihomo-tui install_service
```

## Usage

### Start the TUI Client

```bash
mihomo-tui
```

### Command Line Options

```text
mihomo-tui — terminal UI and daemon manager for mihomo

Usage:
  mihomo-tui [options]                           Start the TUI client
  mihomo-tui server [options]                    Start the background IPC service
  mihomo-tui start [--kernel|--system|--tun]     Start the mihomo kernel (default), enable system proxy or TUN mode (requires IPC; root when daemon runs as root)
  mihomo-tui stop [--kernel|--system|--tun]      Stop the mihomo kernel and disable system proxy (default), disable system proxy or TUN mode
  mihomo-tui restart [--kernel|--system|--tun]   Restart the mihomo kernel (default), re-enable system proxy or re-apply TUN mode
  mihomo-tui status                              Show mihomo kernel status (requires IPC; exit 3 when stopped)
  mihomo-tui subscription import --url/--file/--stdin   Import a subscription
  mihomo-tui install_service [--kernel-was-running=true|false]
                                                 Install the systemd service (root required); optionally restore the kernel state
  mihomo-tui uninstall                           Uninstall the systemd service (root required)
  mihomo-tui grant_operator <user>               Grant a regular user IPC management access (root required)
  mihomo-tui cleanup [--tun-only]                Clean system-proxy and TUN environment (root required; --tun-only keeps shell proxy env)
  mihomo-tui tun_diagnose                        Print a TUN routing dry-run plan (no changes)
  mihomo-tui tun_debug [--apply]                 Print TUN preflight; rebuild rules only with --apply (root required)
  mihomo-tui doctor                              Diagnose system-proxy injection (read-only)
  mihomo-tui unsetshell                          Print shell code to clear proxy vars in the current terminal
                                                 Usage: eval "$(mihomo-tui unsetshell)"
  mihomo-tui version                             Show version information
  mihomo-tui help                                Show this help

Options:
  -d <directory>       Specify the configuration directory
  -standalone          Start an embedded IPC daemon (TUI only)

start/stop/restart modes (combine or omit, default --kernel):
  --kernel             Control the mihomo kernel (default)
  --system             Control the system proxy (shell environment variables)
  --tun                Control TUN mode

subscription import options (exactly one source is required):
  --url <URL>          Import a remote subscription URL
  --file <path>        Read and import a local subscription file
  --stdin              Read subscription content from standard input
  --name <name>        Optional subscription display name
  --via-local-proxy    Refresh a remote URL through the local mihomo HTTP proxy
```

Global options (`-d`, `-standalone`) must be placed before a subcommand. CLI output follows the saved UI language preference (falling back to the OS locale; override with `MIHOMO_TUI_LANG`).

Examples:

```bash
mihomo-tui --standalone
mihomo-tui subscription import --url 'https://example.com/sub?token=***' --name my-subscription
mihomo-tui subscription import --file ./subscription.yaml
cat subscription.txt | mihomo-tui subscription import --stdin --name offline-subscription
sudo mihomo-tui grant_operator <user>
mihomo-tui tun_debug
sudo mihomo-tui tun_debug --apply | tee tun-debug.log
```

`tun_diagnose` and `tun_debug` without arguments are read-only diagnostics: they report the egress interface, project state, active-TUN conflicts, IPv6 risk, and the planned commands without changing networking. Only `sudo mihomo-tui tun_debug --apply` removes and rebuilds **project-owned** TUN policy routes and nftables/iptables-legacy rules.

When TUN is enabled, mihomo-tui installs IPv4 return-path protection before starting the core. It refuses concurrent activation when Clash Verge, another mihomo instance, or sing-box already owns an active TUN default route, protecting Docker, SSH, and VPN return traffic. The repair currently covers IPv4 only and warns when an IPv6 default route exists.


### Common Commands

```bash
# Check / start / stop the mihomo kernel (IPC daemon must already be running)
mihomo-tui status
sudo mihomo-tui start                # kernel only
sudo mihomo-tui start --kernel --system --tun
sudo mihomo-tui start --system       # enable system proxy only
sudo mihomo-tui start --tun          # enable TUN mode only
sudo mihomo-tui stop
sudo mihomo-tui stop --tun
sudo mihomo-tui restart

# Check service status
sudo systemctl status mihomo-tui

# Stop / restart the systemd service (also affects the IPC daemon)
sudo systemctl stop mihomo-tui
sudo systemctl restart mihomo-tui

# Uninstall service
sudo mihomo-tui uninstall
```

## Interface Navigation

Once the TUI is running, use the following keyboard shortcuts:

| Shortcut | Description |
|----------|-------------|
| `Tab` | Switch focus |
| `↑/↓` | Move up/down |
| `Enter` | Confirm selection |
| `Esc` / `q` | Go back / exit |
| `PgUp` / `PgDn` | Page through forms / lists |
| `Space` | Check / uncheck checkbox |

## Project Structure

```
mihomo-tui/
├── cmd/                  # CLI subcommands, help, service install, CLI i18n
├── mihomotui/
│   ├── core/             # Core logic: config, IPC, kernel, system proxy, TUN, logging
│   ├── i18n/             # Localization catalogs (locales/en.yaml, zh-CN.yaml)
│   └── ui/
│       ├── kit/          # Theme, terminal lifecycle, text display, i18n wrappers
│       ├── widget/       # Reusable widgets (button, tabs, cards, modals, scrollbar, sparkline, toast)
│       └── view/         # Pages and navigation
├── scripts/              # Install scripts
├── .github/workflows/    # CI/CD
├── main.go               # Entry point and global argument parsing
└── go.mod
```

## Build

Requires Go 1.27+:

```bash
go build -ldflags="-s -w" -o mihomo-tui .
```

Cross-compilation example (ARM64):

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags="-s -w" -o mihomo-tui-linux-arm64 .
```

## Release Workflow

This project uses GitHub Actions for automated builds and releases:

1. Update the version number locally (`mihomotui/core/version.go`) and add a `CHANGELOG.md` entry
2. Commit and push the code to the GitHub remote (this repository uses `github` as its GitHub remote)
3. Merge the release commit into `main` (the build workflow only publishes tags reachable from `main`; a tag pushed from `dev` alone does not publish artifacts)
4. Create and push an annotated tag:
   `git tag -a v0.x.x -m "v0.x.x" && git push github v0.x.x`
5. GitHub Actions builds multi-architecture binaries and publishes the Release once the tag is reachable from `main`; runs are serialized so pushing both `main` and the tag does not publish twice

## Supported Architectures

| Architecture | Description |
|--------------|-------------|
| `amd64` | x86_64, mainstream servers / PCs |
| `arm64` | aarch64, ARM servers / Raspberry Pi 4 |
| `armv7` | ARMv7, Raspberry Pi 3/4 (32-bit) |
| `386` | i386, legacy device compatibility |

## License

[MIT](LICENSE)
