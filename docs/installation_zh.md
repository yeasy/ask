# 安装指南

本指南介绍在您的系统上安装 ASK 的各种方法。

## 系统要求

- **操作系统**：macOS、Linux 或 Windows（amd64 或 arm64）
- **Git 2.25+**：运行时必需，用于抓取技能和同步仓库；私有仓库需要 2.31+，2.35+ 才能使用稀疏检出（更旧的版本会抓取整个提交）
- **Go 1.26+**：仅从源码构建时需要（仓库固定使用 go1.27.4 工具链，`go` 会自动下载）

---

## macOS 与 Linux（Homebrew）

```bash
brew tap yeasy/tap
brew install --cask yeasy/tap/ask          # 命令行工具
brew install --cask yeasy/tap/ask-desktop  # 桌面应用（仅 macOS）
```

升级：

```bash
brew upgrade --cask yeasy/tap/ask
```

---

## Linux

### 下载二进制文件

发布包命名为 `ask_<version>_<os>_<arch>.tar.gz`，并列在 `checksums.txt` 中。安装前请先校验下载内容：

```bash
VERSION=1.12.0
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

1. 从 [Releases](https://github.com/yeasy/ask/releases) 下载 `ask_<version>_windows_amd64.zip`（或 `_arm64.zip`）
2. 解压 zip 文件
3. 把解压目录加入 `PATH`

### 使用 PowerShell

```powershell
$Version = "1.12.0"
Invoke-WebRequest -Uri "https://github.com/yeasy/ask/releases/download/v$Version/ask_${Version}_windows_amd64.zip" -OutFile "ask.zip"
Expand-Archive -Path "ask.zip" -DestinationPath "C:\tools\ask"

# 加入 PATH（需以管理员身份运行）
[Environment]::SetEnvironmentVariable("Path", $env:Path + ";C:\tools\ask", "Machine")
```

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
