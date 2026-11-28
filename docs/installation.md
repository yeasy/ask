# Installation Guide

This guide covers all methods of installing ASK on your system.

## Requirements

- **Operating system**: macOS, Linux or Windows (amd64 or arm64)
- **Git 2.25+**: required at runtime to fetch skills and sync repositories; private repositories need 2.31+, and 2.35+ enables sparse checkouts (older versions fetch the whole commit)
- **Go 1.26+**: only if you build from source (the repository pins the go1.27.4 toolchain, which `go` downloads automatically)

---

## Install Script (recommended)

**macOS and Linux:**

```bash
curl -fsSL https://raw.githubusercontent.com/yeasy/ask/main/install.sh | sh
```

**Windows (PowerShell):**

```powershell
irm https://raw.githubusercontent.com/yeasy/ask/main/install.ps1 | iex
```

The scripts download the latest release for your OS and architecture, verify it against `checksums.txt`, and install it without `sudo` or administrator rights:

| | Default location | Options |
|---|---|---|
| `install.sh` | `/usr/local/bin` if writable, otherwise `~/.local/bin` | `ASK_VERSION=1.12.4`, `ASK_INSTALL_DIR=<dir>` |
| `install.ps1` | `%LOCALAPPDATA%\Programs\ask` (added to your user `PATH`) | `$env:ASK_VERSION`, `$env:ASK_INSTALL_DIR` |

Run the same command again to upgrade.

---

## macOS and Linux (Homebrew)

```bash
brew install --cask yeasy/tap/ask          # CLI
brew install --cask yeasy/tap/ask-desktop  # Desktop app (macOS only)
```

To update:

```bash
brew upgrade --cask yeasy/tap/ask
```

> [!NOTE]
> `ask` used to be a Homebrew formula, which stopped at 1.9.9. `brew update` migrates it to the cask; if it does not, run `brew uninstall --formula ask && brew install --cask yeasy/tap/ask`.

---

## Linux

### Download a Binary

Release archives are named `ask_<version>_<os>_<arch>.tar.gz` and listed in `checksums.txt`. Verify the download before installing:

```bash
VERSION=1.12.4
ARCH=amd64   # or arm64
curl -LO https://github.com/yeasy/ask/releases/download/v${VERSION}/ask_${VERSION}_linux_${ARCH}.tar.gz
curl -LO https://github.com/yeasy/ask/releases/download/v${VERSION}/checksums.txt
sha256sum --ignore-missing -c checksums.txt
tar xzf ask_${VERSION}_linux_${ARCH}.tar.gz ask
sudo mv ask /usr/local/bin/
```

### Debian / Red Hat Packages

`.deb` and `.rpm` packages (`ask_<version>_linux_<arch>.deb` / `.rpm`) are attached to every release and install the binary to `/usr/bin/ask`:

```bash
sudo dpkg -i ask_${VERSION}_linux_${ARCH}.deb   # Debian/Ubuntu
sudo rpm -i ask_${VERSION}_linux_${ARCH}.rpm    # Fedora/RHEL
```

### Verify Installation

```bash
ask version
```

---

## Windows

Use the [install script](#install-script-recommended). To install by hand, download `ask_<version>_windows_amd64.zip` (or `_arm64.zip`) from [Releases](https://github.com/yeasy/ask/releases), extract `ask.exe`, and put it in a directory on your `PATH`.

---

## Security Prompts on Downloaded Files

ASK's binaries are not yet code-signed. The operating system only checks files that a browser marks as downloaded from the internet, so the install script, Homebrew (which clears the mark after installing) and `go install` never show a prompt. For files downloaded in a browser:

- **macOS** ("Apple could not verify …"): clear the download mark, then run the binary or open the app normally:
  ```bash
  xattr -d com.apple.quarantine ./ask
  xattr -dr com.apple.quarantine /Applications/ask-desktop.app
  ```
  Or open it once, then choose **System Settings > Privacy & Security > Open Anyway**.
- **Windows** ("Windows protected your PC"): choose **More info > Run anyway**, or before running it, right-click the downloaded zip, choose **Properties**, tick **Unblock** and extract again.

Always [verify a manual download](#verify-a-download) first.

---

## Verify a Download

Every release lists SHA-256 checksums in `checksums.txt` (and `ask-desktop-checksums.txt` for the desktop apps):

```bash
sha256sum --ignore-missing -c checksums.txt   # macOS: shasum -a 256 --ignore-missing -c checksums.txt
```

Since 1.12.4 every archive, package and desktop app also has a signed **build provenance attestation**, which proves the file was built by ASK's release workflow from a specific commit of `yeasy/ask`. Verify it with the [GitHub CLI](https://cli.github.com/):

```bash
gh attestation verify ask_1.12.4_darwin_arm64.tar.gz --repo yeasy/ask
```

The install scripts verify checksums automatically.

---

## Go Install

```bash
go install github.com/yeasy/ask@latest
```

Requires Go 1.26 or newer.

---

## Build from Source

### Prerequisites

- **Go** 1.26 or newer
- **Wails** and platform WebView libraries, only for the desktop application

### 1. Build the CLI

```bash
git clone https://github.com/yeasy/ask.git
cd ask
make build                 # go build -trimpath -ldflags "-s -w"
sudo mv ask /usr/local/bin/
```

### 2. Desktop Application

Pre-built desktop apps are attached to every release (`ask-desktop-macos-universal.zip`, `ask-desktop-linux-amd64`, `ask-desktop-windows-amd64.exe`) with their own `ask-desktop-checksums.txt` (`sha256sum --ignore-missing -c ask-desktop-checksums.txt`). Launched without a command, the desktop binary opens the GUI.

To build it from source:

The desktop application is built with [Wails](https://wails.io).

```bash
make install-wails    # Installs the Wails CLI at the version pinned in go.mod
make build-desktop    # Output in build/bin/
```

**macOS:**
- The output is `build/bin/ask-desktop.app`.
- If you see an "unidentified developer" warning, go to **System Settings > Privacy & Security** and click **Open Anyway**.

**Windows:**
- The output is `build/bin/ask-desktop.exe`.
- The WebView2 runtime is required (standard on Windows 10/11).

**Linux:**
- The output is `build/bin/ask-desktop`.
- Install the GTK3 and WebKit2GTK development headers:
  ```bash
  # Debian/Ubuntu
  sudo apt install libgtk-3-dev libwebkit2gtk-4.1-dev

  # Fedora
  sudo dnf install gtk3-devel webkit2gtk4.1-devel
  ```
- With WebKitGTK 4.1 (current distributions), build with `wails build -tags webkit2_41`, as the release workflow does; plain `make build-desktop` expects WebKitGTK 4.0.

---

## Verify Installation

```bash
ask version
ask doctor
```

## Next Steps

1. [Initialize your first project](commands.md#ask-init)
2. [Search for skills](commands.md#ask-skill-search)
3. [Install a skill](commands.md#ask-skill-install)
4. [Check a skill for security issues](commands.md#ask-skill-check)
