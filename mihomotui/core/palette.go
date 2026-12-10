package mihomotui

// 语义色板：深蓝灰底 + 青紫强调（低饱和），供 TUI 主题层统一取色。
//
// 设计约束：
//   - 这里只放"语义"和"十六进制值"，不 import tcell/tview —— mihomotui 是
//     后端逻辑包，UI 层（mihomotui/ui）负责把 hex 转换成终端颜色。
//   - ui 包的主题层会把 tcell.ColorNames 里的 green/yellow/red/gray/blue/
//     white/black 覆盖成本文件里的值，因此 Go 里 `"["+ColorOK+"]"` 拼串与
//     i18n YAML 里的 `[green]` 标签会同时生效，无需逐处迁移。
//   - 新增语义色时：在这里加常量，并在 ui/theme.go 的 namedColors 里登记。
const (
	// PaletteSurface 主背景（深墨蓝灰）。
	PaletteSurface = "#161a23"
	// PaletteSurfaceAlt 次级背景（卡片/表单字段/弹窗）。
	PaletteSurfaceAlt = "#1e2430"
	// PaletteBorder 非焦点边框，刻意低对比，避免界面"框线密布"。
	PaletteBorder = "#2d3646"
	// PaletteTitle 标题与主要文字。
	PaletteTitle = "#c0caf5"
	// PaletteText 正文文字（与标题同色，保持可读性）。
	PaletteText = "#c0caf5"
	// PaletteTextDim 表单标签、列表快捷键等次要文字。
	PaletteTextDim = "#9aa5ce"
	// PaletteMuted 未测试/已停止/占位等弱化信息。
	PaletteMuted = "#565f89"
	// PaletteOK 正常/已连接/低延迟。
	PaletteOK = "#9ece6a"
	// PaletteWarn 偏慢/等待/降级。
	PaletteWarn = "#e0af68"
	// PaletteBad 失败/超时/错误。
	PaletteBad = "#f7768e"
	// PaletteInfo 信息性数值（流量、端口等）。
	PaletteInfo = "#7dcfff"
	// PaletteAccent 焦点/选中/主强调色。
	PaletteAccent = "#7aa2f7"
	// PaletteAccentAlt 次级强调色（紫），用于标签与趋势图。
	PaletteAccentAlt = "#bb9af7"
	// PaletteSelection 选中项背景。
	PaletteSelection = "#2a3242"
)
