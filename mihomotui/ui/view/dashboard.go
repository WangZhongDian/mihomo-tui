package view

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/rivo/tview"
	"github.com/rivo/uniseg"
	"mihomotui/mihomotui/core"
	"mihomotui/mihomotui/ui/kit"
	"mihomotui/mihomotui/ui/widget"
)

// buildSubCardText displays the pools currently exposed to the running mihomo configuration.
func buildSubCardText() string {
	cfg := core.GlobalConfig()
	if len(cfg.SubscriptionPools) == 0 {
		return "[" + core.ColorMuted + "]" + kit.T("dashboard.pool.none_running") + "[-]"
	}
	byID := make(map[string]core.SubscriptionMeta, len(cfg.Subscriptions))
	for _, sub := range cfg.Subscriptions {
		byID[sub.ID] = sub
	}
	var lines []string
	// 最近一次运行时应用失败时，内核仍在跑上一次成功生成的旧配置，
	// 首页必须先给出这条结论，避免用户把旧节点误认为当前配置。
	if status := core.LastRuntimeApply(); status.HasApplied && !status.Applied {
		reason := strings.TrimSpace(status.Error)
		if reason == "" {
			reason = kit.T("dashboard.unknown_reason")
		}
		lines = append(lines, kit.Tf("dashboard.apply_failed", map[string]any{"Stage": status.Stage, "Reason": reason}))
		lines = append(lines, kit.T("dashboard.apply_failed_hint"), "")
	}
	for _, pool := range cfg.SubscriptionPools {
		mode := kit.T("dashboard.pool.mode.failover")
		if pool.Mode == core.SubscriptionPoolModeMerge {
			mode = kit.T("dashboard.pool.mode.merge")
		}
		state := "[green]●[-]"
		if pool.Degraded {
			state = "[yellow]▲[-]"
		}
		if !pool.Enabled {
			// 禁用的池同样列出：否则用户只会看到"暂无已启用订阅池"，
			// 却不知道成员仍在池里但没有参与运行。
			state = "[red]■[-]"
		}
		lines = append(lines, fmt.Sprintf("%s [::b]%s[-]  (%s)", state, kit.SanitizeDisplayText(pool.Name), mode))
		availability := cfg.PoolAvailability(pool)
		if pool.Mode == core.SubscriptionPoolModeMerge {
			lines = append(lines, kit.Tf("dashboard.pool.merge_availability", map[string]any{"Available": availability.Available, "Total": availability.Total}))
		} else if _, ok := byID[pool.ActiveMemberID]; !ok {
			lines = append(lines, kit.T("dashboard.pool.active_missing"))
		}
		if !pool.Enabled {
			lines = append(lines, kit.T("dashboard.pool.disabled_hint"))
		}
		// 在池摘要下逐行展示成员，方便从首页直接确认参与运行的订阅源健康和额度。
		for _, id := range pool.Members {
			sub, ok := byID[id]
			if !ok {
				continue
			}
			status := kit.T("dashboard.subscription.healthy")
			if !core.SubscriptionCacheAvailable(sub) {
				status = kit.T("dashboard.subscription.unavailable")
				if sub.FailureCount > 0 {
					status = kit.Tf("dashboard.subscription.failure_count", map[string]any{"Count": sub.FailureCount})
				}
			}
			current := ""
			if pool.Mode != core.SubscriptionPoolModeMerge && id == pool.ActiveMemberID {
				current = kit.T("dashboard.subscription.current")
			}
			line := fmt.Sprintf("  • %s%s · %s", kit.SanitizeDisplayText(sub.Name), current, status)
			if remaining := subscriptionRemainingText(sub); remaining != "" {
				line += " · " + kit.T("dashboard.subscription.remaining") + " " + remaining
			}
			lines = append(lines, line)
		}
		if pool.Degraded && pool.LastSwitchReason != "" {
			// 切换原因里可能含节点名（带方括号），必须转义否则会被 tview 当成标签吞掉。
			lines = append(lines, "  "+kit.T("dashboard.pool.degraded")+": "+kit.SanitizeDisplayText(pool.LastSwitchReason))
		}
	}
	if len(lines) == 0 {
		return "[" + core.ColorMuted + "]" + kit.T("dashboard.pool.none_enabled") + "[-]"
	}
	return strings.Join(lines, "\n")
}

// trafficSparklineSamples 是流量趋势图的采样点数：约 12 秒窗口
// （mihomo 流量流约 1 秒一个点），足够看出突发又不至于挤爆卡片。
const trafficSparklineSamples = 12

// trafficSparklineWidth 是趋势图的最大宽度（格）。
const trafficSparklineWidth = 20

// trafficRow 组装一行「标签 + 数值 + 趋势图」。
//
// 标签左对齐、数值右对齐、趋势图前留固定间隔：三者都按显示宽度补空格，
// 保证上传/下载两行的趋势图从同一列开始。不做对齐时，中英文标签宽度不同、
// 数值位数不同，图形会参差不齐。
func trafficRow(label, color, value, spark string, labelWidth, valueWidth int) string {
	labelPad := max(labelWidth-uniseg.StringWidth(label), 0)
	valuePad := max(valueWidth-uniseg.StringWidth(value), 0)

	var sb strings.Builder
	sb.WriteString(" [" + core.ColorMuted + "]" + label)
	sb.WriteString(strings.Repeat(" ", labelPad))
	sb.WriteString("[-]  ")
	sb.WriteString(strings.Repeat(" ", valuePad))
	sb.WriteString("[" + color + "]")
	sb.WriteString(value)
	sb.WriteString("[-]")
	if spark != "" {
		// 固定 3 格间隔，让图形与数字之间透气。
		sb.WriteString("   [" + color + "]")
		sb.WriteString(spark)
		sb.WriteString("[-]")
	}
	return sb.String()
}

// buildTrafficText 组装流量卡片正文：三行「标签 + 数值 + 趋势图」。
//
// 趋势图与对应数值同行，而不是单独占两行——独立成行时块字符贴着底边，
// 两行之间没有间隔，视觉上会糊成一团。
//
// 上传与下载之间刻意留一个空行：两行趋势图都贴着行底，直接相邻会让
// 上行的柱顶和下行的柱底视觉上连成一片，分不清属于哪一行。
func buildTrafficText(up, down, totalMB float64, upSamples, downSamples []float64) string {
	labels := []string{
		kit.T("dashboard.traffic.row.up"),
		kit.T("dashboard.traffic.row.down"),
		kit.T("dashboard.traffic.row.total"),
	}
	values := []string{
		fmt.Sprintf("%.2f KB/s", up),
		fmt.Sprintf("%.2f KB/s", down),
		fmt.Sprintf("%.2f MB", totalMB),
	}

	labelWidth, valueWidth := 0, 0
	for i := range labels {
		labelWidth = max(labelWidth, uniseg.StringWidth(labels[i]))
		valueWidth = max(valueWidth, uniseg.StringWidth(values[i]))
	}

	width := trafficSparklineWidth
	if w := len(upSamples); w > 0 && w < width {
		width = w
	}

	rows := []string{
		trafficRow(labels[0], core.ColorInfo, values[0], widget.RenderSparkline(upSamples, width), labelWidth, valueWidth),
		// 每两条数值行之间都留一个空行：块字符贴着行底对齐，
		// 相邻时上行柱顶会和下行柱底连成一片，分不清属于哪一行。
		"",
		trafficRow(labels[1], core.ColorAccentAlt, values[1], widget.RenderSparkline(downSamples, width), labelWidth, valueWidth),
		"",
		trafficRow(labels[2], core.ColorWarn, values[2], "", labelWidth, valueWidth),
	}
	return strings.Join(rows, "\n")
}

// trafficReconnectMinBackoff / trafficReconnectMaxBackoff 控制流量流断线重连的退避区间。
// mihomo 的 /traffic 是长连接，内核重启或端口未就绪时会立刻断开，
// 没有重连就会让流量卡片永远停在初始文案。
const (
	trafficReconnectMinBackoff = 1 * time.Second
	trafficReconnectMaxBackoff = 30 * time.Second
)

// trafficStreamState 保存流量流的累计量与趋势图采样。
// 只在流量 goroutine 内读写；UI 线程只通过 Snapshot 拿到副本。
type trafficStreamState struct {
	totalUp   float64
	totalDown float64
	upRing    *widget.TrafficRing
	downRing  *widget.TrafficRing
}

// consumeTrafficStream 消费一次流量流，直到连接断开或 ctx 取消。
// 返回 received 表示是否至少收到过一个采样点（用于重置重连退避）。
//
// queue 负责把渲染任务投递到 UI 线程（生产环境传 appDo(app, ...)）。
// 抽成回调而不是直接依赖 *tview.Application，是因为测试里没有事件循环，
// 那样调用会阻塞在该函数上，无法覆盖到。
func consumeTrafficStream(ctx context.Context, queue func(func()), statsCard *tview.TextView, state *trafficStreamState) (received bool, err error) {
	api, err := core.GetMihomoAPI()
	if err != nil {
		return false, fmt.Errorf("获取 mihomo API 客户端: %w", err)
	}
	resp, err := api.GetTrafficStream()
	if err != nil {
		return false, fmt.Errorf("建立流量流: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("流量流返回 HTTP %d", resp.StatusCode)
	}

	// scanner.Scan() 会在长连接上阻塞，ctx 取消时无法自己醒来。
	// 因此监听 ctx 并主动关闭 body：关闭会让阻塞的 Read 立刻返回，
	// 避免页面切走后 goroutine 泄漏。
	streamDone := make(chan struct{})
	defer close(streamDone)
	go func() {
		select {
		case <-ctx.Done():
			_ = resp.Body.Close()
		case <-streamDone:
		}
	}()

	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return received, nil
		default:
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if after, ok := strings.CutPrefix(line, "data:"); ok {
			line = strings.TrimSpace(after)
		}
		if line == "" {
			continue
		}
		var traffic struct {
			Up        int64 `json:"up"`
			Down      int64 `json:"down"`
			UpTotal   int64 `json:"upTotal"`
			DownTotal int64 `json:"downTotal"`
		}
		if jsonErr := json.Unmarshal([]byte(line), &traffic); jsonErr != nil {
			continue
		}
		// mihomo 的 /traffic 返回的 up/down 是「字节/秒」(B/s)，不是 bit/s：
		// statistic.Manager 每秒把这一秒累计的字节数 Swap 到 blip，Now() 直接返回该字节数。
		// 早期实现按 bit/s 处理（除以 8）后又当作 KB/s 显示，等于把真实速率放大了
		// 约 128 倍（1024/8），于是没有大流量时也会显示「几十 MB 上传」。
		upSpeed := float64(traffic.Up) / 1024     // B/s -> KB/s
		downSpeed := float64(traffic.Down) / 1024 // B/s -> KB/s
		state.totalUp += upSpeed
		state.totalDown += downSpeed
		state.upRing.Push(upSpeed)
		state.downRing.Push(downSpeed)
		received = true
		// 采样在写 goroutine 内复制一份交给 UI 线程，
		// 避免渲染时与下一次 Push 竞争。
		upSamples := state.upRing.Snapshot()
		downSamples := state.downRing.Snapshot()
		// 总计优先使用 mihomo 的权威累计字段（内核启动至今的字节数）：
		// 它不受采样丢点、断线重连或浮点漂移影响。字段缺失（旧版内核）时
		// 退回本地累加值，本地累加单位是 KB。
		totalMB := (state.totalUp + state.totalDown) / 1024
		if traffic.UpTotal > 0 || traffic.DownTotal > 0 {
			totalMB = float64(traffic.UpTotal+traffic.DownTotal) / (1024 * 1024)
		}
		queue(func() {
			statsCard.SetText(buildTrafficText(upSpeed, downSpeed, totalMB, upSamples, downSamples))
		})
	}
	// ctx 取消时我们会主动关闭 body，scanner 会以 "use of closed network
	// connection" 结束。这属于正常关闭路径，不能当成断线告警。
	if ctx.Err() != nil {
		return received, nil
	}
	if scanErr := scanner.Err(); scanErr != nil {
		return received, fmt.Errorf("读取流量流: %w", scanErr)
	}
	return received, errors.New("流量流已关闭")
}

func subscriptionRemainingText(sub core.SubscriptionMeta) string {
	remaining := sub.RemainingBytes
	if remaining <= 0 && sub.TotalBytes > 0 {
		remaining = sub.TotalBytes - sub.UploadBytes - sub.DownloadBytes
	}
	if remaining <= 0 {
		return ""
	}
	return fmt.Sprintf("%.2fGB", float64(remaining)/(1024*1024*1024))
}

func subscriptionQuotaText(sub core.SubscriptionMeta) string {
	if sub.RemainingBytes > 0 && sub.TotalBytes == 0 {
		return kit.T("dashboard.subscription.remaining") + fmt.Sprintf(" %.2fGB", float64(sub.RemainingBytes)/(1024*1024*1024))
	}
	if sub.TotalGB > 0 {
		return fmt.Sprintf("%.2fGB / %.2fGB", sub.UsedGB, sub.TotalGB)
	}
	return kit.T("dashboard.subscription.metadata_invalid")
}

// NewDashboard 创建首页仪表盘页面
func NewDashboard(app *tview.Application) (kit.Page, func()) {
	ctx, cancel := context.WithCancel(context.Background())

	// 根级 Pages 容器，用于覆盖全屏弹窗（卡片回调需要它，因此先创建）
	rootPages := tview.NewPages()
	rootPages.Focus(func(p tview.Primitive) { app.SetFocus(p) })

	// 结果提示：短文案走提示条，长文案（下载失败的手动指引、停止内核
	// 后的环境变量提示）仍是弹窗。
	showError := func(title, message string) {
		widget.ShowNoticeWithLevel(widget.ToastLevelError, app, rootPages, title, message)
	}
	showSuccess := func(title, message string) {
		widget.ShowNoticeWithLevel(widget.ToastLevelSuccess, app, rootPages, title, message)
	}

	// 订阅信息卡片
	subCard := tview.NewTextView().
		SetText(buildSubCardText()).
		SetDynamicColors(true)
	subCard.SetBorder(true).
		SetTitle(" "+kit.T("dashboard.pool.title")+" ").
		SetTitleAlign(tview.AlignLeft).
		SetBorderPadding(0, 0, 1, 1)

	// 当前节点卡片（动态更新）
	nodeCard := tview.NewTextView().
		SetText(kit.T("dashboard.node.initial")).
		SetDynamicColors(true)
	nodeCard.SetBorder(true).
		SetTitle(" "+kit.T("dashboard.node.title")+" ").
		SetTitleAlign(tview.AlignLeft).
		SetBorderPadding(0, 0, 1, 1)

	updateNodeCard := func() {
		go func() {
			api, err := core.GetMihomoAPI()
			if err != nil {
				return
			}
			groups, err := api.GetProxyGroups()
			if err != nil {
				return
			}

			cfg := core.GlobalConfig()
			proxyMode := cfg.ProxyMode

			// 构建 group 查找映射
			groupMap := make(map[string]*core.ProxyGroup, len(groups))
			for i := range groups {
				groupMap[groups[i].Name] = &groups[i]
			}

			var text string

			switch proxyMode {
			case "direct":
				text = kit.T("dashboard.node.direct")
			case "global":
				group := groupMap["GLOBAL"]
				if group != nil && len(group.Nodes) > 0 {
					var activeNode *core.ProxyNode
					if group.Now != "" {
						for i := range group.Nodes {
							if group.Nodes[i].Name == group.Now {
								activeNode = &group.Nodes[i]
								break
							}
						}
					}
					if activeNode == nil {
						activeNode = &group.Nodes[0]
					}
					delayColor := widget.DelayColor(activeNode.Delay)
					delayText := widget.DelayText(activeNode.Delay)
					// 节点/策略组名来自订阅，可能含国旗 emoji：按显示宽度归一化，
					// 否则部分终端会把国旗渲染成 4 格并与后面的文字重叠。
					nodeName := kit.SanitizeDisplayText(activeNode.Name)
					nodeType := kit.SanitizeDisplayText(activeNode.Type)
					groupLabel := kit.SanitizeDisplayText(group.Name)
					text = kit.Tf("dashboard.node.active", map[string]any{
						"Color": core.ColorOK, "Node": nodeName, "Type": nodeType, "Group": groupLabel,
						"widget.DelayColor": delayColor, "Delay": delayText,
					})
				} else {
					text = kit.T("dashboard.node.global_empty")
				}
			default: // rule 及其他模式
				groupName := cfg.DefaultProxyGroup
				group := groupMap[groupName]
				if group == nil && len(groups) > 0 {
					// fallback：优先找 Selector 或 URLTest
					for i := range groups {
						if groups[i].Type == "Selector" || groups[i].Type == "URLTest" {
							group = &groups[i]
							break
						}
					}
				}
				if group == nil {
					return
				}

				// Fallback / LoadBalance 不显示当前节点
				if group.Type == "Fallback" || group.Type == "LoadBalance" {
					text = kit.Tf("dashboard.node.automatic", map[string]any{
						"Color": core.ColorOK,
						"Group": kit.SanitizeDisplayText(group.Name), "Type": kit.SanitizeDisplayText(group.Type),
					})
				} else {
					var activeNode *core.ProxyNode
					if group.Now != "" {
						for i := range group.Nodes {
							if group.Nodes[i].Name == group.Now {
								activeNode = &group.Nodes[i]
								break
							}
						}
					}
					if activeNode == nil && len(group.Nodes) > 0 {
						activeNode = &group.Nodes[0]
					}
					if activeNode == nil {
						return
					}

					delayColor := widget.DelayColor(activeNode.Delay)
					delayText := widget.DelayText(activeNode.Delay)

					// 节点/策略组名来自订阅，可能含国旗 emoji：按显示宽度归一化，
					// 否则部分终端会把国旗渲染成 4 格并与后面的文字重叠。
					nodeName := kit.SanitizeDisplayText(activeNode.Name)
					nodeType := kit.SanitizeDisplayText(activeNode.Type)
					groupLabel := kit.SanitizeDisplayText(group.Name)
					text = kit.Tf("dashboard.node.active", map[string]any{
						"Color": core.ColorOK, "Node": nodeName, "Type": nodeType, "Group": groupLabel,
						"widget.DelayColor": delayColor, "Delay": delayText,
					})
				}
			}

			appDo(app, func() {
				nodeCard.SetText(text)
			})
		}()
	}

	// 网络设置卡片（可交互）
	netCard, refreshNetCard := newNetSettingsCard(app, rootPages)

	// 代理模式卡片（可交互）
	modeCard, refreshModeCard := newProxyModeCard(app)
	// 流量统计卡片
	statsCard := tview.NewTextView().
		SetText(kit.T("dashboard.traffic.initial")).
		SetDynamicColors(true)
	statsCard.SetBorder(true).
		SetTitle(" "+kit.T("dashboard.traffic.title")+" ").
		SetTitleAlign(tview.AlignLeft).
		SetBorderPadding(0, 0, 1, 1)

	// 根级 Pages 容器与弹窗（已在页面开头创建，供各卡片共用）

	// 内核状态卡片（使用根级提示条/弹窗）。停止内核会自动关闭系统代理，
	// 因此把网络设置卡片的刷新回调传进去，保证显示与实际一致。
	kernelCard := newKernelStatusCard(app, showError, showSuccess, ctx, refreshNetCard)

	// 使用 Grid 构建卡片网格布局
	grid := tview.NewGrid().
		SetRows(0, 0, 0).
		SetColumns(0, 0).
		SetBorders(false).
		AddItem(subCard, 0, 0, 1, 1, 0, 0, false).
		AddItem(nodeCard, 0, 1, 1, 1, 0, 0, false).
		AddItem(netCard, 1, 0, 1, 1, 0, 0, true).
		AddItem(modeCard, 1, 1, 1, 1, 0, 0, true).
		AddItem(statsCard, 2, 0, 1, 1, 0, 0, false).
		AddItem(kernelCard, 2, 1, 1, 1, 0, 0, true)
	grid.SetBackgroundColor(tview.Styles.PrimitiveBackgroundColor)

	rootPages.AddPage("main", grid, true, true)

	// 流量流 goroutine
	//
	// mihomo 的 /traffic 是长连接：内核重启、端口未就绪、网络抖动都会让它
	// 直接断开。早期实现失败一次就 return，导致流量卡片永远停在初始文案，
	// 且没有任何提示或日志。这里改为带退避的重连。
	go func() {
		time.Sleep(1 * time.Second)
		updateNodeCard()
		state := &trafficStreamState{
			upRing:   widget.NewTrafficRing(trafficSparklineSamples),
			downRing: widget.NewTrafficRing(trafficSparklineSamples),
		}
		backoff := trafficReconnectMinBackoff
		for {
			select {
			case <-ctx.Done():
				return
			default:
			}
			// 流量流约 1 秒一个点。不可见时跳过绘制：否则停在别的页面时
			// 这里每秒仍会触发一次整屏重绘，在无备用屏幕的终端里持续灌满
			// 主屏幕滚动缓冲。数据累计照常进行，切回首页后下一帧即可看到。
			received, err := consumeTrafficStream(ctx, func(f func()) {
				if pageIsVisible("home") {
					appDo(app, f)
				}
			}, statsCard, state)
			if err != nil {
				core.Warnf("流量流中断: %v（%s 后重连）", err, backoff)
			}
			if received {
				// 收到过数据说明连接确实是通的，重置退避避免抖动后长时间空等。
				backoff = trafficReconnectMinBackoff
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			backoff = min(backoff*2, trafficReconnectMaxBackoff)
		}
	}()

	// 定时刷新节点卡片。只在首页可见时刷新：否则用户停在别的页面时，
	// 这里的 5 秒时钟仍会不断触发整屏重绘，在无备用屏幕的终端里会把
	// 主屏幕滚动缓冲灌满（见 page_visibility.go）。
	go func() {
		ticker := time.NewTicker(core.DefaultRefreshInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if !pageIsVisible("home") {
					continue
				}
				updateNodeCard()
				// 同步 daemon 的运行时应用结果，使"配置未生效"提示能随状态变化。
				if client, cerr := core.GetIPCClient(); cerr == nil {
					_, _ = client.IPCGetMihomoStatus()
				}
				appDo(app, func() { subCard.SetText(buildSubCardText()) })
			}
		}
	}()

	refresh := func() {
		subCard.SetText(buildSubCardText())
		refreshNetCard()
		refreshModeCard()
		updateNodeCard()
	}

	page := &kit.PageWrapper{Primitive: rootPages, Context: ctx, Cancel: cancel}
	return page, refresh
}

// newKernelStatusCard 创建内核状态卡片（显示运行状态 + 外部资源 + 启停按钮）
// onKernelStopped 在停止内核后调用（此时系统代理已被自动关闭），用于刷新相关卡片显示。
func newKernelStatusCard(app *tview.Application, showError, showSuccess func(string, string), ctx context.Context, onKernelStopped func()) tview.Primitive {
	statusText := tview.NewTextView().
		SetDynamicColors(true).
		SetTextAlign(tview.AlignCenter)

	resText := tview.NewTextView().
		SetDynamicColors(true)

	actionBtn := widget.NewButton(kit.T("dashboard.kernel.start"))
	resBtn := widget.NewButton(kit.T("dashboard.resources.download"))

	isRunning := false
	pid := 0
	installedVersion := ""
	resourceInfos := []core.ExternalResourceInfo{}
	launchMode := ""

	updateResText := func() {
		var sb strings.Builder
		sb.WriteString("[::b] " + kit.T("dashboard.resources.title") + "[-:-:-]\n")
		allExist := true
		for _, r := range resourceInfos {
			if r.Exists {
				fmt.Fprintf(&sb, " ["+core.ColorOK+"]●[-] %s  %s\n",
					r.Name, core.FormatSize(r.Size))
			} else {
				fmt.Fprintf(&sb, " ["+core.ColorMuted+"]○[-] %s  "+kit.T("dashboard.resources.not_downloaded")+"\n", r.Name)
				allExist = false
			}
		}
		resText.SetText(sb.String())
		if allExist {
			resBtn.SetLabel(kit.T("dashboard.resources.update"))
		} else {
			resBtn.SetLabel(kit.T("dashboard.resources.download"))
		}
	}

	modeText := func() string {
		if launchMode == "embedded" {
			return "[" + core.ColorInfo + "]" + kit.T("dashboard.kernel.embedded") + "[-]"
		}
		return "[" + core.ColorWarn + "]" + kit.T("dashboard.kernel.standalone") + "[-]"
	}

	updateStatus := func() {
		var binaryStatus string
		if installedVersion != "" {
			binaryStatus = kit.Tf("dashboard.kernel.installed", map[string]any{"Color": core.ColorOK, "Version": installedVersion})
		} else {
			binaryStatus = "[" + core.ColorMuted + "]○[-] " + kit.T("dashboard.kernel.not_installed")
		}
		if isRunning {
			statusText.SetText(kit.Tf("dashboard.kernel.running", map[string]any{
				"Color": core.ColorOK, "Mode": modeText(), "PID": pid, "Binary": binaryStatus,
			}))
			actionBtn.SetLabel(kit.T("dashboard.kernel.stop"))
		} else {
			statusText.SetText(kit.Tf("dashboard.kernel.stopped", map[string]any{
				"Color": core.ColorMuted, "Mode": modeText(), "Binary": binaryStatus,
			}))
			actionBtn.SetLabel(kit.T("dashboard.kernel.start"))
		}
		updateResText()
	}

	refreshStatus := func() {
		go func() {
			client, err := core.GetIPCClient()
			if err != nil {
				return
			}
			status, err := client.IPCGetMihomoStatus()
			if err != nil {
				return
			}
			version, _ := client.IPCGetMihomoVersion()
			resources, _ := client.IPCCheckExternalResources()
			info, _ := client.IPCGetDaemonInfo()
			appDo(app, func() {
				isRunning = status.Running
				pid = status.PID
				installedVersion = version
				if resources != nil {
					resourceInfos = resources
				}
				if info != nil {
					launchMode = info.LaunchMode
				}
				updateStatus()
			})
		}()
	}

	actionBtn.SetSelectedFunc(func() {
		// 启停内核要重新生成配置、拉起子进程、设置 TUN 路由，可能持续数秒。
		// 之前点下去完全没有反馈，状态卡片要等 3 秒轮询才变。
		actionBtn.SetBusy(true)
		go func() {
			defer actionBtn.SetBusy(false)
			client, err := core.GetIPCClient()
			if err != nil {
				appDo(app, func() {
					showError(kit.T("dashboard.connection_failed"), err.Error())
				})
				return
			}
			if isRunning {
				if err := client.IPCStopMihomo(); err != nil {
					appDo(app, func() {
						showError(kit.T("dashboard.kernel.stop_failed"), err.Error())
					})
					return
				}
				// 内核停掉后代理端口不再监听：同步关闭系统代理，
				// 否则新开终端会拿到指向死端口的变量。
				disabled, derr := core.DisableSystemProxyOnKernelStop()
				if derr != nil {
					core.Warnf("停止内核后关闭系统代理失败: %v", derr)
				}
				if onKernelStopped != nil {
					appDo(app, onKernelStopped)
				}
				if disabled {
					appDo(app, func() {
						showError(kit.T("dashboard.kernel.stopped_title"), kit.T("dashboard.kernel.proxy_auto_disabled")+"\n\n"+
							core.SystemProxyClearHint())
					})
				}
			} else {
				if err := client.IPCStartMihomo(); err != nil {
					appDo(app, func() {
						showError(kit.T("dashboard.kernel.start_failed"), err.Error())
					})
					return
				}
			}
			time.Sleep(500 * time.Millisecond)
			refreshStatus()
		}()
	})

	externalManualHelp := func(cause error) string {
		var sb strings.Builder
		sb.WriteString(cause.Error())
		sb.WriteString("\n\n" + kit.T("dashboard.resources.manual_help"))
		for _, resource := range resourceInfos {
			if resource.Path == "" {
				continue
			}
			fmt.Fprintf(&sb, "\n%s: %s", resource.Name, resource.Path)
		}
		return sb.String()
	}

	resBtn.SetSelectedFunc(func() {
		// 下载 geoip/geosite 是几十 MB 的网络往返，此前只把按钮文字改成
		// "下载中…"，既不动、也不防连点。改成按钮内转圈 + 禁用重复提交。
		resBtn.SetBusy(true)
		go func() {
			defer resBtn.SetBusy(false)
			client, err := core.GetIPCClient()
			if err == nil {
				err = client.IPCDownloadExternalResources()
			}
			if err != nil {
				appDo(app, func() {
					showError(kit.T("dashboard.resources.download_failed"), externalManualHelp(err))
					updateResText()
				})
				return
			}
			appDo(app, func() {
				showSuccess(kit.T("dashboard.resources.download_succeeded"), kit.T("dashboard.resources.updated"))
				updateResText()
			})
		}()
	})

	updateStatus()

	buttons := tview.NewFlex().
		AddItem(actionBtn, 0, 1, true).
		AddItem(resBtn, 0, 1, true)

	card := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(statusText, 0, 1, false).
		AddItem(resText, 0, 1, false).
		AddItem(buttons, 1, 0, true)
	card.SetBorder(true).SetTitle(" "+kit.T("dashboard.kernel.title")+" ").SetBorderPadding(0, 0, 1, 1)
	card.SetBackgroundColor(tview.Styles.PrimitiveBackgroundColor)

	// 定时刷新状态。只在首页可见时刷新（理由同上：避免后台持续触发重绘）。
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(1 * time.Second):
			if pageIsVisible("home") {
				refreshStatus()
			}
		}
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if pageIsVisible("home") {
					refreshStatus()
				}
			}
		}
	}()

	return card
}

// newNetSettingsCard 创建可交互的网络设置卡片（状态实时同步）
// pages 由仪表盘传入，用于在卡片内弹出确认/结果弹窗。
func newNetSettingsCard(app *tview.Application, pages *tview.Pages) (tview.Primitive, func()) {
	activeTab := 0
	daemonIsRoot := false

	content := tview.NewTextView().SetDynamicColors(true)

	tabBar := widget.NewTabBar()
	var update func()
	tabBar.Add(kit.T("dashboard.network.system_proxy"), func() {
		activeTab = 0
		tabBar.SetActive(0)
		update()
	})
	tabBar.Add(kit.T("dashboard.network.tun"), func() {
		activeTab = 1
		tabBar.SetActive(1)
		update()
	})
	tabBar.SetActive(0)

	statusIndicator := tview.NewTextView().SetDynamicColors(true)
	toggleBtn := widget.NewButton(kit.T("dashboard.network.disable"))
	// bottom 在 update 之后才创建，但 update 里要按新标签重算按钮列宽
	// （"关闭"↔"开启"、尤其英文 Enable↔Disable 宽度不同，固定列宽会截断
	// 或用不到的空列），所以先声明后赋值。
	var bottom *tview.Flex

	update = func() {
		cfg := core.GlobalConfig()
		// 系统代理开关是本用户偏好，读取本地客户端偏好而非 daemon 配置
		proxyEnabled := core.GetSystemProxyPreference()
		tunEnabled := cfg.System.TUN
		if activeTab == 0 {
			if proxyEnabled {
				content.SetText(kit.T("dashboard.network.proxy_enabled"))
				statusIndicator.SetText(" [" + core.ColorOK + "::b]●[-:-:-] " + kit.T("dashboard.status.running") + " ")
				toggleBtn.SetLabel(kit.T("dashboard.network.disable"))
			} else {
				content.SetText(kit.T("dashboard.network.proxy_disabled"))
				statusIndicator.SetText(" [" + core.ColorMuted + "]○[-:-:-] " + kit.T("dashboard.status.stopped") + " ")
				toggleBtn.SetLabel(kit.T("dashboard.network.enable"))
			}
		} else {
			if tunEnabled {
				content.SetText(kit.T("dashboard.network.tun_enabled"))
				statusIndicator.SetText(" [" + core.ColorOK + "::b]●[-:-:-] " + kit.T("dashboard.status.running") + " ")
				toggleBtn.SetLabel(kit.T("dashboard.network.disable"))
			} else {
				var msg string
				if !daemonIsRoot {
					msg = kit.T("dashboard.network.tun_disabled_root_required_prefix") + core.ColorError + kit.T("dashboard.network.tun_disabled_root_required_suffix")
				} else {
					msg = kit.T("dashboard.network.tun_disabled")
				}
				content.SetText(msg)
				statusIndicator.SetText(" [" + core.ColorMuted + "]○[-:-:-] " + kit.T("dashboard.status.stopped") + " ")
				toggleBtn.SetLabel(kit.T("dashboard.network.enable"))
			}
		}
		// 标签变了，按钮所需列宽也跟着变：中文"开启/关闭"同宽，
		// 英文 Enable/Disable 不同，写死会截断文字。
		if bottom != nil {
			bottom.ResizeItem(toggleBtn, toggleBtn.MinWidth(), 0)
		}
	}

	// 异步获取守护进程权限信息
	go func() {
		client, err := core.GetIPCClient()
		if err != nil {
			return
		}
		info, err := client.IPCGetDaemonInfo()
		if err != nil {
			return
		}
		daemonIsRoot = info.IsRoot
		if app != nil {
			appDo(app, update)
		}
	}()

	toggleBtn.SetSelectedFunc(func() {
		systemProxyTab := activeTab == 0
		if systemProxyTab {
			// 系统代理是当前 TUI 用户的本地偏好：写本用户环境变量 + 本地偏好文件，
			// 不写入 daemon 全局配置，避免多用户共享 daemon 时互相覆盖。
			enable := !core.GetSystemProxyPreference()
			// 注入 shell 配置块 + 同步会话环境要读写多个文件、还可能拉起
			// systemctl/dbus，有可感知的耗时；点下去必须立刻给出"正在跑"的反馈，
			// 否则用户会以为没点上而重复点击（与内核启停按钮同一套反馈）。
			toggleBtn.SetBusy(true)
			ToggleSystemProxy(app, pages, enable, func() {
				toggleBtn.SetBusy(false)
				update()
			})
			return
		}
		enable := !core.GlobalConfig().System.TUN
		toggleBtn.SetBusy(true)
		go func() {
			defer toggleBtn.SetBusy(false)
			// 基于服务端最新配置提交单字段变更，避免整份覆盖并发修改
			if _, err := core.MutateServerConfig(func(cfg *core.Config) {
				cfg.System.TUN = enable
			}); err != nil {
				core.Warnf("网络设置同步失败: %v", err)
			}
			if app != nil {
				appDo(app, update)
			}
		}()
	})

	update()

	bottom = tview.NewFlex().
		AddItem(statusIndicator, 0, 1, false).
		// 固定列宽必须按文字宽度算：这里原来写 0，而 fixedSize=0 且
		// proportion=0 在 tview 里宽度恒为 0，整颗按钮根本画不出来，
		// 表现为"开关不见了"。固定列宽用 MinWidth()，标签变化时在
		// update 里用 ResizeItem 同步。
		AddItem(toggleBtn, toggleBtn.MinWidth(), 0, true)

	card := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(tabBar, 1, 0, true).
		AddItem(content, 0, 1, false).
		AddItem(bottom, 1, 0, true)

	card.SetBorder(true).SetTitle(" "+kit.T("dashboard.network.title")+" ").SetBorderPadding(0, 0, 1, 1)
	card.SetBackgroundColor(tview.Styles.PrimitiveBackgroundColor)

	return card, update
}

// newProxyModeCard 创建可交互的代理模式卡片
func newProxyModeCard(app *tview.Application) (tview.Primitive, func()) {
	modes := []string{kit.T("dashboard.mode.rule"), kit.T("dashboard.mode.global"), kit.T("dashboard.mode.direct")}
	modeValues := []string{"rule", "global", "direct"}
	descriptions := []string{
		kit.T("dashboard.mode.rule_description"),
		kit.T("dashboard.mode.global_description"),
		kit.T("dashboard.mode.direct_description"),
	}

	cfg := core.GlobalConfig()
	activeMode := 0
	for i, v := range modeValues {
		if cfg.ProxyMode == v {
			activeMode = i
			break
		}
	}

	content := tview.NewTextView().SetDynamicColors(true)

	tabBar := widget.NewTabBar()
	// refresh 在下方定义（从本地缓存恢复显示），点击回调失败时用于回滚显示
	var refresh func()

	update := func() {
		tabBar.SetActive(activeMode)
		content.SetText(descriptions[activeMode])
	}

	// applyMode 切换代理模式并持久化。失败时回滚到本地缓存里的实际生效值。
	applyMode := func(idx int) {
		mode := modeValues[idx]
		if mode == core.GlobalConfig().ProxyMode {
			return // 模式未变化，不触发保存
		}
		activeMode = idx
		update()
		go func() {
			// 基于服务端最新配置提交单字段变更，避免整份覆盖并发修改
			if _, err := core.MutateServerConfig(func(cfg *core.Config) {
				cfg.ProxyMode = mode
			}); err != nil {
				core.Warnf("切换代理模式失败: %v", err)
				if app != nil {
					appDo(app, refresh)
				}
			}
		}()
	}

	for i, mode := range modes {
		idx := i
		tabBar.Add(mode, func() { applyMode(idx) })
	}

	update()

	card := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(tabBar, 1, 0, true).
		AddItem(content, 0, 1, false)
	card.SetBorder(true).SetTitle(" "+kit.T("dashboard.mode.title")+" ").SetBorderPadding(0, 0, 1, 1)
	card.SetBackgroundColor(tview.Styles.PrimitiveBackgroundColor)

	refresh = func() {
		cfg := core.GlobalConfig()
		for i, v := range modeValues {
			if cfg.ProxyMode == v {
				activeMode = i
				break
			}
		}
		update()
	}

	return card, refresh
}
