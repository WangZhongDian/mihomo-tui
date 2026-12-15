package core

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

// 低色深（8/16 色）调色板。
//
// 真彩色下的十六进制值在只有 8 或 16 个 ANSI 槽位的终端里会被 tcell 按
// CIE 距离硬塞进最近的槽位，结果整张调色板塌缩：
//
//	#2d3646（边框） -> black
//	#161a23（背景） -> black
//
// 两者变成同一个颜色，**所有卡片边框、分隔线、卡片底色全部消失**，界面
// 只剩文字散落在黑色背景上——这正是 Web 终端（1Panel / xterm.js 等，
// 常见 TERM=xterm 即 8 色）里看到的外观异常。
//
// 这里显式列出低色深下的语义色，只使用对应色数里确实存在的 ANSI 色名，
// 保证"边框可见、焦点可见、状态色分得开"这三个基本可用性。
const (
	// 8 色：只有 black/maroon/green/olive/navy/purple/teal/silver。
	// 亮色（lime/aqua/yellow/blue）在 8 色终端里不存在，不能使用。
	//
	// 槽位紧张，必须保证这些"必须互相区分"的配对不撞色：
	//   - Border(teal) ≠ Surface(black)        —— 边框可见
	//   - Border(teal) ≠ Accent(silver)        —— 滚动条滑块≠轨道、焦点边框≠普通边框
	//   - Accent(silver) ≠ Surface(black)      —— 焦点按钮可见
	//   - AccentAlt(purple) ≠ Surface(black)   —— 按下态可见
	//   - OK/Warn/Bad = green/olive/maroon     —— 状态色分得开
	// 无法区分的退化（8 色下必然）：
	//   - Text/TextDim/Accent 同为 silver      —— 焦点靠边框与填充底色区分
	//   - Border/Muted/Info 同为 teal          —— 弱化信息与边框同色
	PaletteLow8Surface    = "black"
	PaletteLow8SurfaceAlt = "black"
	PaletteLow8Border     = "teal" // 与 Accent 必须不同，否则滚动条滑块消失
	PaletteLow8Text       = "silver"
	PaletteLow8TextDim    = "silver"
	PaletteLow8Muted      = "teal"
	PaletteLow8OK         = "green"
	PaletteLow8Warn       = "olive"
	PaletteLow8Bad        = "maroon"
	PaletteLow8Info       = "teal"
	PaletteLow8Accent     = "silver"
	PaletteLow8AccentAlt  = "purple"
	PaletteLow8Selection  = "navy"

	// 16 色：额外有 gray/red/lime/yellow/blue/fuchsia/aqua/white。
	// 状态色在这里才能用上真正的亮色，边框也可用 gray 保持低对比。
	//
	// 这里存的是 tcell 的 ANSI 常量名，由 ui/kit/theme.go 映射到
	// tcell.ColorGray 等常量——**不能**经 tcell.ColorNames 字符串查表，
	// 那张表会被 installNamedColors 覆盖成调色板 hex，二次查表会拿到
	// 上一轮的 hex 而不是 ANSI 槽位（实测会让 16 色档位整个失效）。
	//
	// Accent 取 aqua 而不是 blue：ANSI 16 色里的 blue 是 #0000ff（很暗），
	// 黑字压在上面只有 2.4:1、蓝字压在 navy 选中底上只有 1.9:1，按钮与
	// Tab 的选中态几乎读不出来。aqua 是 16 色里唯一亮蓝系的槽位（对比度
	// 16.7:1），语义上也最接近真彩的 #7aa2f7。
	PaletteLow16Surface    = "black"
	PaletteLow16SurfaceAlt = "black"
	PaletteLow16Border     = "gray"
	PaletteLow16Text       = "white"
	PaletteLow16TextDim    = "silver"
	PaletteLow16Muted      = "gray"
	PaletteLow16OK         = "lime"
	PaletteLow16Warn       = "yellow"
	PaletteLow16Bad        = "red"
	PaletteLow16Info       = "teal"
	PaletteLow16Accent     = "aqua"
	PaletteLow16AccentAlt  = "fuchsia"
	PaletteLow16Selection  = "navy"

	// MoreContrast：输入框补全选中项与下拉框展开列表的普通项底色，
	// 其上的文字是 PrimitiveBackgroundColor（黑）。
	//   - 必须与 PrimaryTextColor 不同，否则下拉列表的"选中项"与"普通项"
	//     看起来一模一样（tview 用 PrimaryTextColor 画选中项）；
	//   - 必须亮到让黑字可读（8 色里 silver 最亮，但 silver 已是正文色，
	//     只能退一步用 teal）。
	PaletteLow8MoreContrast  = "teal"
	PaletteLow16MoreContrast = "aqua"
)
