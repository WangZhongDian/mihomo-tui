package view

import (
	"fmt"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mihomotui/mihomotui/core"
	"mihomotui/mihomotui/ui/kit"
	"mihomotui/mihomotui/ui/widget"
)

func formatSize(kb float64) string {
	if kb >= 1024*1024 {
		return fmt.Sprintf("%.2f GB", kb/1024/1024)
	}
	if kb >= 1024 {
		return fmt.Sprintf("%.2f MB", kb/1024)
	}
	return fmt.Sprintf("%.2f KB", kb)
}

func formatSpeed(bps float64) string {
	if bps >= 1024*1024 {
		return fmt.Sprintf("%.2f MB/s", bps/1024/1024)
	}
	if bps >= 1024 {
		return fmt.Sprintf("%.2f KB/s", bps/1024)
	}
	return fmt.Sprintf("%.2f B/s", bps)
}

// NewConnectionsPage 创建连接页面
func NewConnectionsPage(app *tview.Application) tview.Primitive {
	connections := []core.Connection{}

	activeTab := true // true=活跃, false=已关闭
	filterKeyword := ""

	// 统计信息
	statsText := tview.NewTextView().
		SetDynamicColors(true).
		SetText("")

	// 关闭全部按钮
	closeAllBtn := widget.NewButton(kit.T("connections.close_all"))
	closeAllBtn.SetSelectedFunc(func() {
		// 关闭全部连接要遍历内核里的会话表，连接多时并不瞬时；
		// 按钮内转圈让用户知道请求已经发出。
		closeAllBtn.SetBusy(true)
		go func() {
			defer closeAllBtn.SetBusy(false)
			api, err := core.GetMihomoAPI()
			if err != nil {
				return
			}
			_ = api.CloseAllConnections()
		}()
	})

	// 第一行工具栏：统计 + 关闭全部
	topBar := tview.NewFlex().
		AddItem(statsText, 0, 1, false).
		AddItem(closeAllBtn, closeAllBtn.MinWidth(), 0, true)

	// Tab 切换：活跃 / 已关闭
	// refreshTable 在下方定义，这里先声明以便回调引用。
	var refreshTable func()
	// 表格当前可视行数，由页面 DrawFunc 写入；refreshTable 用它收敛滚动偏移。
	lastTableHeight := 0
	tabBar := widget.NewTabBar()
	tabBar.Add(kit.T("connections.active"), func() {
		activeTab = true
		refreshTable()
	})
	tabBar.Add(kit.T("connections.closed"), func() {
		activeTab = false
		refreshTable()
	})
	tabBar.SetActive(0)

	// 过滤输入框
	inputField := tview.NewInputField().
		SetPlaceholder(" " + kit.T("connections.filter")).
		SetFieldBackgroundColor(tview.Styles.PrimitiveBackgroundColor)
	inputField.SetBorder(true)

	// 第二行工具栏
	midBar := tview.NewFlex().
		AddItem(tabBar, 20, 0, true).
		AddItem(nil, 2, 0, false).
		AddItem(inputField, 0, 1, true)

	// 连接表格
	table := tview.NewTable().
		SetBorders(false).
		SetSelectable(true, false).
		SetSeparator(' ')

	// 更新统计信息
	updateStats := func() {
		totalDown, totalUp := 0.0, 0.0
		activeCount := 0
		for _, c := range connections {
			if c.Active {
				activeCount++
				totalDown += c.Download
				totalUp += c.Upload
			}
		}
		statsText.SetText(kit.Tf("connections.stats", map[string]any{
			"Color": core.ColorWarn, "Count": activeCount,
			"Download": formatSize(totalDown), "Upload": formatSize(totalUp),
		}))
	}

	// 刷新表格
	refreshTable = func() {
		table.Clear()

		// 表头
		headers := []string{
			kit.T("connections.header.host"), kit.T("connections.header.download"), kit.T("connections.header.upload"),
			kit.T("connections.header.download_speed"), kit.T("connections.header.upload_speed"), kit.T("connections.header.chain"),
		}
		for i, h := range headers {
			cell := tview.NewTableCell("[::b] " + h + " ").
				SetTextColor(tview.Styles.SecondaryTextColor).
				SetSelectable(false)
			table.SetCell(0, i, cell)
		}

		row := 1
		for _, c := range connections {
			if activeTab && !c.Active {
				continue
			}
			if !activeTab && c.Active {
				continue
			}
			if filterKeyword != "" && !strings.Contains(c.Host, filterKeyword) {
				continue
			}

			activeMarker := "[" + core.ColorOK + "]●[-] "
			if !c.Active {
				activeMarker = "[" + core.ColorMuted + "]○[-] "
			}

			table.SetCell(row, 0, tview.NewTableCell(" "+activeMarker+kit.SanitizeDisplayText(c.Host)))
			table.SetCell(row, 1, tview.NewTableCell(" "+formatSize(c.Download)))
			table.SetCell(row, 2, tview.NewTableCell(" "+formatSize(c.Upload)))
			table.SetCell(row, 3, tview.NewTableCell(" "+formatSpeed(c.DownSpeed)))
			table.SetCell(row, 4, tview.NewTableCell(" "+formatSpeed(c.UpSpeed)))
			// 链路里包含节点名，可能含国旗 emoji，统一归一化避免宽度错位。
			table.SetCell(row, 5, tview.NewTableCell(" "+kit.SanitizeDisplayText(c.Chain)))
			row++
		}

		// 数据骤减时收敛滚动偏移（原因见 clampTableOffset 的注释）。
		if offset, _ := table.GetOffset(); offset > maxTableOffset(row-1, lastTableHeight) {
			table.SetOffset(maxTableOffset(row-1, lastTableHeight), 0)
		}

		updateStats()
	}

	// 过滤
	inputField.SetChangedFunc(func(text string) {
		filterKeyword = text
		refreshTable()
	})

	// 速度计算状态
	var prevConns []core.Connection
	var prevTime time.Time

	refreshWithSpeed := func(newConns []core.Connection) {
		now := time.Now()
		if !prevTime.IsZero() && len(prevConns) > 0 {
			elapsed := now.Sub(prevTime).Seconds()
			if elapsed > 0 {
				prevMap := make(map[string]core.Connection)
				for _, c := range prevConns {
					prevMap[c.ID] = c
				}
				for i := range newConns {
					if prev, ok := prevMap[newConns[i].ID]; ok {
						// Download/Upload 单位是 KB，差值 * 1024 = B，除以秒 = B/s
						newConns[i].DownSpeed = (newConns[i].Download - prev.Download) * 1024 / elapsed
						newConns[i].UpSpeed = (newConns[i].Upload - prev.Upload) * 1024 / elapsed
						if newConns[i].DownSpeed < 0 {
							newConns[i].DownSpeed = 0
						}
						if newConns[i].UpSpeed < 0 {
							newConns[i].UpSpeed = 0
						}
					}
				}
			}
		}
		prevConns = make([]core.Connection, len(newConns))
		copy(prevConns, newConns)
		prevTime = now
		connections = newConns
		refreshTable()
	}

	// 定时从 IPC 获取真实连接数据。只在连接页可见时拉取与刷新：
	// 否则停在别的页面时这里仍每 2 秒触发一次整屏重绘（见 page_visibility.go）。
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			if !pageIsVisible("connections") {
				continue
			}
			api, err := core.GetMihomoAPI()
			if err != nil {
				continue
			}
			conns, err := api.GetConnectionsParsed()
			if err != nil {
				continue
			}
			appDo(app, func() {
				refreshWithSpeed(conns)
			})
		}
	}()

	refreshTable()

	content := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(topBar, 1, 0, false).
		AddItem(midBar, 3, 0, true).
		AddItem(table, 0, 1, true)

	// 记录表格的可视行数，供 refreshTable 收敛滚动偏移。
	// Table 自己不会在行数变少时夹取 rowOffset，必须由页面补这一步。
	content.SetDrawFunc(func(screen tcell.Screen, x, y, width, height int) (int, int, int, int) {
		// topBar 1 行 + midBar 3 行 = 4 行固定开销。
		if h := max(height-4, 1); h != lastTableHeight {
			lastTableHeight = h
		}
		return x, y, width, height
	})
	return content
}
