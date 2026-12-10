package mihomotui

import "time"

// 默认端口
const (
	DefaultHTTPPort   = 7890
	DefaultSOCKS5Port = 7891
	DefaultMixedPort  = 7892
	DefaultRedirPort  = 7893
	DefaultTProxyPort = 7894
)

// 文件与目录名
const (
	ConfigDirName    = "mihomo-tui"
	ConfigFileName   = "config.yaml"
	MihomoConfigName = "config.yaml"
	SubscriptionsDir = "subscriptions"
)

// 时间与间隔
const (
	TimeFormatShort          = "2006-01-02 15:04"
	TimeFormatLog            = "2006-01-02 15:04:05"
	DayInSeconds             = 86400
	HealthCheckInterval      = 300
	ProgressBarWidth         = 20
	DefaultRefreshInterval   = 5 * time.Second
	DefaultStreamInterval    = 200 * time.Millisecond
	DefaultDaemonWaitTimeout = 5 * time.Second
	DefaultIPCRequestTimeout = 30 * time.Second
)

// Socket 路径
const (
	SocketDir  = "/var/run/mihomo-tui"
	SocketFile = "daemon.sock"
)

// 缓冲区大小
const (
	DownloadBufferSize = 32 * 1024
)

// 延迟状态常量
const (
	DelayUntested = -3 // 未测试
	DelayTesting  = -2 // 测试中
	DelayTimeout  = -1 // 超时/失败
)

// 颜色常量（tview 动态颜色标签）。
//
// 这些值会被 ui/theme.go 在启动时重定向到 mihomotui/palette.go 的语义色板，
// 因此这里写的是"色名"而不是具体 hex：Go 侧 `"["+ColorOK+"]"` 拼串与 i18n
// YAML 里的 `[green]` 共用同一张 tcell.ColorNames 表，一处覆盖全局生效。
// 新增语义色时：先在 palette.go 定义，再在 ui/theme.go 的 installNamedColors 登记。
const (
	ColorOK        = "green"
	ColorWarn      = "yellow"
	ColorError     = "red"
	ColorMuted     = "gray"
	ColorInfo      = "blue"
	ColorHeader    = "blue::b"
	ColorAccent    = "accent"
	ColorAccentAlt = "accentalt"
)

// 可选的策略规则列表
var (
	PolicyList = []string{"Auto", "DIRECT", "REJECT", "Manual", "Fallback", "Load-Balance"}
)

// 下载 URL
const (
	DefaultMihomoDownloadURL  = "https://github.com/MetaCubeX/mihomo/latest/download/"
	DefaultGeoIPDownloadURL   = "https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/geoip-lite.dat"
	DefaultGeoSiteDownloadURL = "https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/geosite.dat"
)
