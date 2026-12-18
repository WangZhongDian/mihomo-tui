package view

import (
	"bufio"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/rivo/tview"
	"github.com/rivo/uniseg"
	"mihomotui/mihomotui/core"
	"mihomotui/mihomotui/ui/kit"
	"mihomotui/mihomotui/ui/widget"
)

// LogEntry 单条日志
type LogEntry struct {
	Time  string
	Level string
	Msg   string
}

const maxLogBuffer = 2000

// batchLogEntry 批量日志缓冲条目
type batchLogEntry struct {
	entries []LogEntry
}

// formatLogLine 把一条日志格式化为带颜色的单行文本。
//
// 日志正文来自 mihomo 与订阅节点名，含 `[US美国圣何塞02-0.1倍…]` 这类方括号
// 段落时，tview 会把它们当成颜色/区域标签解析：轻则整段被吞掉，重则按标签
// 宽度重新排版，把后续文字叠到同一行（表现为"叠字"）。正文必须转义为字面量。
//
// 时间与级别是本函数自己生成的可信文本，保持原样以保留颜色与对齐。
func formatLogLine(entry LogEntry) string {
	color := "white"
	switch entry.Level {
	case "DEBUG":
		color = "gray"
	case "INFO":
		color = "green"
	case "WARNING":
		color = "yellow"
	case "ERROR":
		color = "red"
	}
	msg := kit.SanitizeDisplayText(entry.Msg)
	return fmt.Sprintf("[%s]%s [%-7s] %s[-]\n", color, entry.Time, entry.Level, msg)
}

// logFollowAction 描述追加日志后应如何调整滚动位置。
type logFollowAction int

const (
	// followStay 保持当前视口不动（用户关掉了自动跟随）。
	followStay logFollowAction = iota
	// followTail 滚到底部，跟随最新日志。
	followTail
)

// decideFollow 根据开关状态决定追加日志后的滚动行为。
//
// 抽成纯函数是为了能脱离 tview 直接测试：开关语义（默认跟随、
// 关闭后停在原位置）是这个功能的全部内容，值得单独锁住。
func decideFollow(autoScroll bool) logFollowAction {
	if autoScroll {
		return followTail
	}
	return followStay
}

// followToggleWidth 按标签显示宽度计算复选框所需列数。
//
// tview 的 Checkbox 前缀是 "[X] "（4 列），标签本身宽度随语言变化
// （中文"自动滚到底部"比英文"Follow tail"宽）。固定列宽在窄终端会
// 把左侧下拉框挤掉，因此按实际显示宽度计算。
func followToggleWidth() int {
	// [X] + 空格 + 标签 + 左右各 1 格留白
	return 4 + uniseg.StringWidth(kit.T("logs.autoscroll")) + 2
}

// NewLogsPage 创建日志页面
func NewLogsPage(app *tview.Application) tview.Primitive {
	logs := make([]LogEntry, 0, maxLogBuffer)
	currentLevel := "" // "" 表示全部

	// 日志级别下拉框
	levelDropdown := tview.NewDropDown().
		SetLabel(" " + kit.T("logs.level") + " ").
		SetFieldBackgroundColor(tview.Styles.PrimitiveBackgroundColor)
	levelDropdown.AddOption(kit.T("logs.level.all"), nil)
	levelDropdown.AddOption("DEBUG", nil)
	levelDropdown.AddOption("INFO", nil)
	levelDropdown.AddOption("WARNING", nil)
	levelDropdown.AddOption("ERROR", nil)
	levelDropdown.SetCurrentOption(0)

	// 清空按钮
	clearBtn := widget.NewButton(kit.T("logs.clear"))

	// 自动跟随开关：开启时新日志到达后自动滚到底部。
	//
	// tview 没有 Switch 控件，用 Checkbox 表达开关语义（方框勾选）。
	// 默认开启：日志页的主要用途就是看最新输出。
	autoScroll := true
	followToggle := tview.NewCheckbox().
		SetLabel(" " + kit.T("logs.autoscroll") + " ").
		SetChecked(true)

	// 顶部工具栏
	//
	// 复选框按标签宽度自适应，不固定列宽：中文标签在窄终端下会撑破固定宽度，
	// 把下拉框挤没。级别下拉框吃掉剩余空间，窄屏时优先保证它可用。
	toolbar := tview.NewFlex().
		AddItem(levelDropdown, 0, 1, true).
		AddItem(nil, 2, 0, false).
		AddItem(followToggle, followToggleWidth(), 0, true).
		AddItem(nil, 2, 0, false).
		AddItem(clearBtn, clearBtn.MinWidth(), 0, true)

	// 日志显示区域：关闭自动重绘，由批量定时器统一控制
	logView := tview.NewTextView().
		SetDynamicColors(true).
		SetScrollable(true).
		SetWrap(true)

	// applyFollow 在追加文本后校正滚动位置。
	//
	// 关键：TextView.Write 内部只根据 trackEnd 决定是否跟到底，而
	// ScrollToBeginning 会把 trackEnd 置 false。若不显式处理，
	// 关闭开关后仍会因为 trackEnd 为 true 而继续自动滚到底。
	applyFollow := func() {
		switch decideFollow(autoScroll) {
		case followTail:
			logView.ScrollToEnd()
		case followStay:
			// 不跟随时把视口固定住：记录当前偏移，写入后恢复，
			// 避免新日志把用户正在看的位置顶走。
			row, column := logView.GetScrollOffset()
			logView.ScrollTo(row, column)
		}
	}

	// 批量追加到视图：用 strings.Builder 一次性写入，减少 TextView 内部重排
	batchAppendToView := func(entries []LogEntry) {
		var b strings.Builder
		for _, entry := range entries {
			if currentLevel != "" && entry.Level != currentLevel {
				continue
			}
			b.WriteString(formatLogLine(entry))
		}
		if b.Len() > 0 {
			fmt.Fprint(logView, b.String())
			applyFollow()
		}
	}

	// 重新渲染全部日志（仅在切换级别时使用）
	renderAllLogs := func() {
		logView.Clear()
		var b strings.Builder
		for _, entry := range logs {
			if currentLevel != "" && entry.Level != currentLevel {
				continue
			}
			b.WriteString(formatLogLine(entry))
		}
		if b.Len() > 0 {
			fmt.Fprint(logView, b.String())
		}
		applyFollow()
	}

	// 开关切换：打开时立刻跳到底部，关闭时停在当前位置。
	followToggle.SetChangedFunc(func(checked bool) {
		autoScroll = checked
		if checked {
			logView.ScrollToEnd()
		}
	})

	// 级别切换
	levelDropdown.SetSelectedFunc(func(text string, index int) {
		if index == 0 {
			currentLevel = ""
		} else {
			currentLevel = text
		}
		renderAllLogs()
	})

	// 清空
	clearBtn.SetSelectedFunc(func() {
		logs = logs[:0]
		logView.Clear()
		applyFollow()
	})

	// 批量日志缓冲 channel + 定时刷新
	logBatchCh := make(chan []LogEntry, 16)

	// 消费者：定时批量刷新到 UI
	go func() {
		ticker := time.NewTicker(200 * time.Millisecond)
		defer ticker.Stop()

		var pending []LogEntry
		for {
			select {
			case batch, ok := <-logBatchCh:
				if !ok {
					// channel 关闭，刷完剩余退出
					if len(pending) > 0 {
						appDo(app, func() {
							batchAppendToView(pending)
						})
					}
					return
				}
				pending = append(pending, batch...)

			case <-ticker.C:
				if len(pending) == 0 {
					continue
				}
				if !pageIsVisible("logs") {
					// 页面不可见时不写入视图，也就不会触发整屏重绘。
					// 保留最新的一部分待切回后补上，但不在内存里无限增长。
					if len(pending) > maxLogBuffer {
						pending = pending[len(pending)-maxLogBuffer:]
					}
					continue
				}
				// 复制一份 pending，清空原切片，然后在 UI 线程写入
				toFlush := make([]LogEntry, len(pending))
				copy(toFlush, pending)
				pending = pending[:0]

				appDo(app, func() {
					// 同步更新内存日志缓存
					for _, entry := range toFlush {
						if len(logs) >= maxLogBuffer {
							logs = logs[1:]
						}
						logs = append(logs, entry)
					}
					batchAppendToView(toFlush)
				})
			}
		}
	}()

	// 获取 mihomo 实时日志流
	go func() {
		api, err := core.GetMihomoAPI()
		if err != nil {
			core.Warnf("获取日志流失败: %v", err)
			return
		}
		resp, err := api.GetLogsStream("")
		if err != nil {
			core.Warnf("获取日志流失败: %v", err)
			return
		}
		defer resp.Body.Close()

		scanner := bufio.NewScanner(resp.Body)
		var batch []LogEntry
		const batchSize = 100

		flushBatch := func() {
			if len(batch) == 0 {
				return
			}
			// 复制后发送到 channel，避免被后续修改覆盖
			toSend := make([]LogEntry, len(batch))
			copy(toSend, batch)
			select {
			case logBatchCh <- toSend:
			default:
				// channel 满则丢弃最老的一批，保证不阻塞 SSE 读取线程
				select {
				case <-logBatchCh:
				default:
				}
				select {
				case logBatchCh <- toSend:
				default:
				}
			}
			batch = batch[:0]
		}

		for scanner.Scan() {
			line := scanner.Text()
			// mihomo /logs 返回 SSE 格式: data: {"type":"info","payload":"xxx"}
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			if after, ok := strings.CutPrefix(line, "data:"); ok {
				line = strings.TrimSpace(after)
			}
			if line == "" {
				continue
			}
			var logMsg struct {
				Type    string `json:"type"`
				Payload string `json:"payload"`
			}
			if err := json.Unmarshal([]byte(line), &logMsg); err != nil {
				continue
			}
			level := "INFO"
			switch logMsg.Type {
			case "debug":
				level = "DEBUG"
			case "warning":
				level = "WARNING"
			case "error":
				level = "ERROR"
			}
			batch = append(batch, LogEntry{
				Time:  time.Now().Format("15:04:05"),
				Level: level,
				Msg:   logMsg.Payload,
			})

			if len(batch) >= batchSize {
				flushBatch()
			}
		}
		// 刷完最后一批
		flushBatch()
	}()

	// 主布局
	//
	// 工具栏只占 1 行；3 行高度来自上下各 1 行的留白。此前把工具栏本身
	// 塞进 3 行高度里，各控件按自己的策略纵向对齐（按钮居中、下拉框贴顶），
	// 结果「清空」掉到了第二行，看起来像换行错位。
	page := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(nil, 1, 0, false).
		AddItem(toolbar, 1, 0, true).
		AddItem(nil, 1, 0, false).
		AddItem(logView, 0, 1, true)

	return page
}
