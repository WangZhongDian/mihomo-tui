# mihomo-tui

mihomo-tui 是 [mihomo](https://github.com/MetaCubeX/mihomo)（Clash Meta）的终端 UI 与守护进程管理工具。基于 [rivo/tview](https://github.com/rivo/tview) 开发，面向 Linux 无桌面服务器环境：TUI 通过 IPC 连接守护进程，安全管理 mihomo 进程、订阅、规则、内核版本与网络能力。

[English README](README.md)

## 功能特性

- **代理管理** — 可视化节点列表，支持按延迟排序、多选测速、自动选择最优节点
- **订阅池与主动接管** — URL、本地文件、粘贴内容和标准输入导入；daemon 主动校验、缓存订阅，保留最后可用版本并支持离线启动
- **高可用订阅池** — 支持顺序主备自动故障切换及合并模式；展示活动源、缓存、健康状态、失败次数与切换原因
- **订阅额度信息** — 解析常见 `subscription-userinfo` / CDN 前缀响应头、到期时间与运行期 provider 元数据
- **规则管理** — 查看当前生效规则；内置规则可启用/禁用、编辑、排序、恢复默认；自定义规则支持前置或后置
- **内核与资源管理** — 缓存 Release 版本列表，支持多版本下载、切换、删除和进度展示；可管理 GeoIP / GeoSite 下载地址
- **连接监控** — 实时查看活跃连接、流量统计与连接详情
- **延迟测试** — 批量节点延迟测试，可视化结果排序
- **系统代理** — 一键开启/关闭系统代理（HTTP/SOCKS5）
- **TUN 模式** — 支持 TUN 模式与路由配置
- **组网/VPN 绕过** — 系统设置中可将指定 IP/CIDR/域名加入 TUN `route-exclude-address`，解决 NetBird 等组网 STUN 被劫持问题
- **日志查看** — 实时滚动日志，支持过滤与暂停
- **systemd 服务** — 内置服务安装/卸载，开机自启支持
- **鼠标支持** — 支持鼠标点击操作按钮、切换页面和选择节点
- **动态分页** — 终端尺寸变化时自动适配表单和代理列表分页
- **TUN Docker 兼容** — 修复 TUN 模式下 Docker 容器回包路由问题，宿主机端口可被容器正常访问

## 界面预览

### 首页

![首页](docs/home.png)

### 代理页面

![代理页面](docs/proxy.png)

### 规则页面

![规则页面](docs/rules.png)

### 资源管理

![资源管理](docs/mihomo_manager.png)

## 系统要求

- **操作系统**: Linux（amd64 / arm64 / armv7 / 386）
- **运行模式**: 需 root 权限安装服务；TUI 客户端普通用户可运行

## 快速安装

使用官方一键安装脚本（推荐）：

```bash
sudo bash -c "$(curl -fsSL https://raw.githubusercontent.com/WangZhongDian/mihomo-tui/main/scripts/install.sh)"
```

指定版本安装：

```bash
sudo bash -c "$(curl -fsSL https://raw.githubusercontent.com/WangZhongDian/mihomo-tui/main/scripts/install.sh)" -s -- -v v0.3.0
```

安装完成后会自动注册 systemd 服务并启动。

## 手动安装

1. 前往 [Releases](https://github.com/WangZhongDian/mihomo-tui/releases) 页面下载对应架构的二进制文件
2. 将可执行文件放入系统 PATH（如 `/usr/local/bin`）
3. 安装 systemd 服务：

```bash
sudo mihomo-tui install_service
```

## 使用方法

### 启动 TUI 客户端

```bash
mihomo-tui
```

### 命令行选项

```text
mihomo-tui — mihomo 终端 UI 配置工具

用法:
  mihomo-tui [选项]              启动 TUI 客户端
  mihomo-tui server [选项]       启动后台 IPC 服务
  mihomo-tui start [--kernel|--system|--tun]     启动 mihomo 内核（默认）、系统代理或 TUN 模式（需 IPC 服务；root 守护进程下需 root）
  mihomo-tui stop [--kernel|--system|--tun]      停止 mihomo 内核并关闭系统代理（默认）、关闭系统代理或关闭 TUN 模式（需 IPC 服务；root 守护进程下需 root）
  mihomo-tui restart [--kernel|--system|--tun]   重启 mihomo 内核（默认）、重新启用系统代理或重新应用 TUN 模式（需 IPC 服务；root 守护进程下需 root）
  mihomo-tui status              查询 mihomo 内核状态（需 IPC 服务）
  mihomo-tui subscription import --url/--file/--stdin  导入订阅
  mihomo-tui install_service [--kernel-was-running=true|false]
                              安装为 systemd 服务（需 root）；可按安装前内核状态恢复启动
  mihomo-tui uninstall           卸载 systemd 服务（需 root）
  mihomo-tui grant_operator 用户  授予普通用户订阅管理权限（需 root）
  mihomo-tui cleanup [--tun-only]     清理系统代理和 TUN 环境（需 root；--tun-only 仅清 TUN 规则）
  mihomo-tui tun_diagnose        输出 TUN 路由 dry-run 计划（不修改系统）
  mihomo-tui tun_debug [--apply] 输出 TUN 预检；--apply 时重建修复并输出日志（需 root）
  mihomo-tui doctor              诊断系统代理注入状态（只读，不改配置）
  mihomo-tui unsetshell          输出清除当前终端代理变量的 shell 代码
                                用法: eval "$(mihomo-tui unsetshell)"
  mihomo-tui version             显示版本信息
  mihomo-tui help                                显示帮助

选项:
  -d <目录>          指定配置目录
  -standalone         启动嵌入式服务端（一体模式；仅 TUI）

start/stop/restart 选项（可组合，省略时默认 --kernel）：
  --kernel            控制 mihomo 内核（默认）
  --system            控制系统代理（shell 环境变量）
  --tun               控制 TUN 模式

subscription import 导入选项（必须且只能选择一种来源）:
  --url <URL>         导入远程订阅 URL
  --file <路径>       读取本地订阅文件并导入内容
  --stdin             从标准输入读取订阅内容
  --name <名称>       可选的订阅显示名称
  --via-local-proxy   刷新远端 URL 时通过本地 mihomo HTTP 代理
```

全局选项（`-d`、`-standalone`）需放在子命令之前。命令行输出会跟随界面语言偏好（未设置时跟随系统语言，可用 `MIHOMO_TUI_LANG` 覆盖）。

示例：

```bash
mihomo-tui --standalone
mihomo-tui subscription import --url 'https://example.com/sub?token=***' --name 我的订阅
mihomo-tui subscription import --file ./subscription.yaml
cat subscription.txt | mihomo-tui subscription import --stdin --name 离线订阅
sudo mihomo-tui grant_operator <用户名>
mihomo-tui tun_debug
sudo mihomo-tui tun_debug --apply | tee tun-debug.log
```

`tun_diagnose` 与不带参数的 `tun_debug` 均为只读诊断：显示出口接口、项目状态、其他活跃 TUN 冲突、IPv6 风险和拟执行命令，不会修改系统网络。只有 `sudo mihomo-tui tun_debug --apply` 才会清理并重建**项目所有**的 TUN 策略路由与 nftables/iptables-legacy 规则。

启用 TUN 时，mihomo-tui 会在启动内核前安装 IPv4 回包保护；若检测到 Clash Verge、其他 mihomo 或 sing-box 已有活跃 TUN 默认路由，将拒绝并发启用，避免破坏 Docker、SSH 和 VPN 回包。该回包修复仅覆盖 IPv4；检测到 IPv6 默认路由时会提示风险。


### 常用命令

```bash
# 查看 / 启停 mihomo 内核（需 IPC 守护进程已运行）
mihomo-tui status
sudo mihomo-tui start                # 仅启动内核
sudo mihomo-tui start --kernel --system --tun
sudo mihomo-tui start --system       # 仅开启系统代理
sudo mihomo-tui start --tun          # 仅开启 TUN 模式
sudo mihomo-tui stop
sudo mihomo-tui stop --tun
sudo mihomo-tui restart

# 查看服务状态
sudo systemctl status mihomo-tui

# 停止/重启服务（会连带影响 IPC 守护进程）
sudo systemctl stop mihomo-tui
sudo systemctl restart mihomo-tui

# 卸载服务
sudo mihomo-tui uninstall
```

## 界面导航

启动 TUI 后，使用以下快捷键操作：

| 快捷键 | 说明 |
|--------|------|
| `Tab` | 切换焦点 |
| `↑/↓` | 上下移动 |
| `Enter` | 确认选择 |
| `Esc` / `q` | 返回/退出 |
| `PgUp` / `PgDn` | 表单/列表翻页 |
| `Space` | 复选框选中/取消 |

## 项目结构

```
mihomo-tui/
├── cmd/                  # 命令行子命令、帮助、服务安装、CLI 多语言
├── mihomotui/
│   ├── core/             # 核心逻辑：配置、IPC、内核、系统代理、TUN、日志
│   ├── i18n/             # 多语言词条（locales/en.yaml、zh-CN.yaml）
│   └── ui/
│       ├── kit/          # 主题、终端生命周期、文本显示、i18n 包装
│       ├── widget/       # 通用组件（按钮、Tab、卡片、弹窗、滚动条、趋势图、Toast）
│       └── view/         # 页面视图与导航
├── scripts/              # 安装脚本
├── .github/workflows/    # CI/CD
├── main.go               # 程序入口与全局参数解析
└── go.mod
```

## 构建

需要 Go 1.27+：

```bash
go build -ldflags="-s -w" -o mihomo-tui .
```

交叉编译示例（ARM64）：

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags="-s -w" -o mihomo-tui-linux-arm64 .
```

## 发布流程

本项目使用 GitHub Actions 自动构建和发布：

1. 本地更新版本号（`mihomotui/core/version.go`）并补充 `CHANGELOG.md` 条目
2. 提交代码并推送到 GitHub 远端（本仓库的 GitHub remote 名为 `github`）
3. 将发布提交合并进入 `main`（构建工作流只发布能从 `main` 到达的 tag；仅在 `dev` 上推 tag 不会发布产物）
4. 打附注 tag 并推送：
   `git tag -a v0.x.x -m "v0.x.x" && git push github v0.x.x`
5. 当 tag 可从 `main` 到达时，GitHub Actions 自动构建多架构二进制并发布到 Release 页面；工作流已串行化，同时推送 `main` 和 tag 不会重复发布

## 支持的架构

| 架构 | 说明 |
|------|------|
| `amd64` | x86_64，主流服务器/PC |
| `arm64` | aarch64，ARM 服务器/树莓派 4 |
| `armv7` | ARMv7，树莓派 3/4（32位） |
| `386` | i386，旧设备兼容 |

## 许可证

[MIT](LICENSE)
