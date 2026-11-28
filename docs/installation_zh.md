# 安装指南

本指南介绍在您的系统上安装 ASK 的各种方法。

## 系统要求

- **操作系统**：macOS、Linux 或 Windows（amd64 或 arm64）
- **Git 2.25+**：运行时必需，用于抓取技能和同步仓库；私有仓库需要 2.31+，2.35+ 才能使用稀疏检出（更旧的版本会抓取整个提交）
- **Go 1.26+**：仅从源码构建时需要（仓库固定使用 go1.27.4 工具链，`go` 会自动下载）

---

## 安装脚本（推荐）

**macOS 与 Linux：**

```bash
curl -fsSL https://raw.githubusercontent.com/yeasy/ask/main/install.sh | sh
```

**Windows（PowerShell）：**

```powershell
irm https://raw.githubusercontent.com/yeasy/ask/main/install.ps1 | iex
```

脚本会下载适合当前系统和架构的最新版本，用 `checksums.txt` 校验后安装，不需要 `sudo` 或管理员权限：

| | 默认位置 | 选项 |
|---|---|---|
| `install.sh` | `/usr/local/bin`（可写时），否则 `~/.local/bin` | `ASK_VERSION=1.12.4`、`ASK_INSTALL_DIR=<目录>` |
| `install.ps1` | `%LOCALAPPDATA%\Programs\ask`（自动加入用户 `PATH`） | `$env:ASK_VERSION`、`$env:ASK_INSTALL_DIR` |

再次运行同一条命令即可升级。

---

## macOS 与 Linux（Homebrew）

```bash
brew install --cask yeasy/tap/ask          # 命令行工具
brew install --cask yeasy/tap/ask-desktop  # 桌面应用（仅 macOS）
```

升级：

```bash
brew upgrade --cask yeasy/tap/ask
```

> [!NOTE]
> `ask` 早期以 Homebrew formula 发布，停留在 1.9.9。`brew update` 会自动迁移到 cask；如果没有迁移，请运行 `brew uninstall --formula ask && brew install --cask yeasy/tap/ask`。

---

## Linux

### 下载二进制文件

发布包命名为 `ask_<version>_<os>_<arch>.tar.gz`，并列在 `checksums.txt` 中。安装前请先校验下载内容：

```bash
VERSION=1.12.4
ARCH=amd64   # 或 arm64
curl -LO https://github.com/yeasy/ask/releases/download/v${VERSION}/ask_${VERSION}_linux_${ARCH}.tar.gz
curl -LO https://github.com/yeasy/ask/releases/download/v${VERSION}/checksums.txt
sha256sum --ignore-missing -c checksums.txt
tar xzf ask_${VERSION}_linux_${ARCH}.tar.gz ask
sudo mv ask /usr/local/bin/
```

### Debian / Red Hat 软件包

每个版本都附带 `.deb` 和 `.rpm` 软件包（`ask_<version>_linux_<arch>.deb` / `.rpm`），会把二进制文件安装到 `/usr/bin/ask`：

```bash
sudo dpkg -i ask_${VERSION}_linux_${ARCH}.deb   # Debian/Ubuntu
sudo rpm -i ask_${VERSION}_linux_${ARCH}.rpm    # Fedora/RHEL
```

### 验证安装

```bash
ask version
```

---

## Windows

推荐使用[安装脚本](#安装脚本推荐)。手动安装：从 [Releases](https://github.com/yeasy/ask/releases) 下载 `ask_<version>_windows_amd64.zip`（或 `_arm64.zip`），解压出 `ask.exe`，放到 `PATH` 中的某个目录。

---

## 下载文件的安全提示

ASK 的二进制目前还没有代码签名。操作系统只检查被浏览器标记为“来自互联网”的文件，所以通过安装脚本、Homebrew（安装后会清除该标记）或 `go install` 安装都不会弹出提示。对于在浏览器中下载的文件：

- **macOS**（“Apple 无法验证……”）：清除下载标记后即可正常运行或打开：
  ```bash
  xattr -d com.apple.quarantine ./ask
  xattr -dr com.apple.quarantine /Applications/ask-desktop.app
  ```
  也可以先打开一次，再到 **系统设置 > 隐私与安全性** 点击 **仍要打开**。
- **Windows**（“Windows 已保护你的电脑”）：点击 **更多信息 > 仍要运行**；或者在运行前右键下载的 zip，选择 **属性**，勾选 **解除锁定** 后重新解压。

手动下载的文件请先[校验](#校验下载文件)。

---

## 校验下载文件

每个版本都在 `checksums.txt`（桌面应用为 `ask-desktop-checksums.txt`）中列出 SHA-256 校验值：

```bash
sha256sum --ignore-missing -c checksums.txt   # macOS：shasum -a 256 --ignore-missing -c checksums.txt
```

从 1.12.4 起，每个压缩包、安装包和桌面应用还带有签名的**构建来源证明（build provenance attestation）**，证明该文件由 ASK 的发布流水线从 `yeasy/ask` 的某个具体提交构建。用 [GitHub CLI](https://cli.github.com/) 校验：

```bash
gh attestation verify ask_1.12.4_darwin_arm64.tar.gz --repo yeasy/ask
```

安装脚本会自动校验 checksum。

---

## Go Install

```bash
go install github.com/yeasy/ask@latest
```

需要 Go 1.26 或更高版本。

---

## 从源码构建

### 前置条件

- **Go** 1.26 或更高版本
- **Wails** 及平台 WebView 库，仅构建桌面应用时需要

### 1. 构建命令行工具

```bash
git clone https://github.com/yeasy/ask.git
cd ask
make build                 # go build -trimpath -ldflags "-s -w"
sudo mv ask /usr/local/bin/
```

### 2. 桌面应用

每个版本都附带预构建的桌面应用（`ask-desktop-macos-universal.zip`、`ask-desktop-linux-amd64`、`ask-desktop-windows-amd64.exe`）以及单独的 `ask-desktop-checksums.txt`（`sha256sum --ignore-missing -c ask-desktop-checksums.txt`）。不带命令启动时，桌面程序会直接打开图形界面。

从源码构建：

桌面应用基于 [Wails](https://wails.io) 构建。

```bash
make install-wails    # 安装与 go.mod 中版本一致的 Wails CLI
make build-desktop    # 产物位于 build/bin/
```

**macOS：**
- 产物为 `build/bin/ask-desktop.app`。
- 如果出现“无法验证开发者”的警告，请前往 **系统设置 > 隐私与安全性**，点击 **仍要打开**。

**Windows：**
- 产物为 `build/bin/ask-desktop.exe`。
- 需要 WebView2 运行时（Windows 10/11 已自带）。

**Linux：**
- 产物为 `build/bin/ask-desktop`。
- 需要安装 GTK3 和 WebKit2GTK 开发头文件：
  ```bash
  # Debian/Ubuntu
  sudo apt install libgtk-3-dev libwebkit2gtk-4.1-dev

  # Fedora
  sudo dnf install gtk3-devel webkit2gtk4.1-devel
  ```
- 使用 WebKitGTK 4.1（当前发行版的默认版本）时，请像发布流水线一样执行 `wails build -tags webkit2_41`；直接运行 `make build-desktop` 需要 WebKitGTK 4.0。

---

## 验证安装

```bash
ask version
ask doctor
```

## 下一步

1. [初始化第一个项目](commands_zh.md#ask-init)
2. [搜索技能](commands_zh.md#ask-skill-search)
3. [安装技能](commands_zh.md#ask-skill-install)
4. [检查技能的安全问题](commands_zh.md#ask-skill-check)
