package view

import (
	"sync"
	"sync/atomic"
)

// pageVisibility 按页面名记录该页面当前是否可见。
//
// 为什么需要它：首页、连接页、规则列表各有自己的后台定时刷新
// （5 秒 / 2 秒 / 10 秒），此前不管用户停在哪一页都在跑。在没有备用屏幕的
// 终端里，每次刷新都会触发一次整屏重绘并追加进主屏幕滚动缓冲——用户
// 明明停在代理页，后台首页的 5 秒时钟仍会把一屏内容灌进去，最终触发
// 1Panel 的「输出已截断」并打乱布局。
//
// 以导航切换为准（app.go 的 switchPage 调用 SetPageVisible）。
type pageVisibility struct {
	visible atomic.Bool
}

func (v *pageVisibility) markVisible(b bool) { v.visible.Store(b) }

// IsVisible 报告该页面当前是否可见。
func (v *pageVisibility) IsVisible() bool { return v.visible.Load() }

var (
	pageVisibilityFor sync.Map // string -> *pageVisibility
	// pageVisibilityMu 串行化「按名取标记 + 默认可见性」的初始化，
	// 避免两个 goroutine 同时首次访问同一页面时各自创建一份。
	pageVisibilityMu sync.Mutex
)

// visibilityFor 返回页面名对应的可见性标记（不存在时创建）。
//
// 首页默认可见（程序启动后停在那里）；其余页面默认不可见，
// 直到 switchPage 切过去时由 SetPageVisible 打开。
func visibilityFor(page string) *pageVisibility {
	if existing, ok := pageVisibilityFor.Load(page); ok {
		return existing.(*pageVisibility)
	}
	pageVisibilityMu.Lock()
	defer pageVisibilityMu.Unlock()
	if existing, ok := pageVisibilityFor.Load(page); ok {
		return existing.(*pageVisibility)
	}
	v := &pageVisibility{}
	if page == "home" {
		v.markVisible(true)
	}
	pageVisibilityFor.Store(page, v)
	return v
}

// SetPageVisible 供 app.go 的 switchPage 调用：切换页面时更新可见性。
//
// 集中在这里而不是让每页自己挂 OnShow/Stop：页面构造时还不知道自己会不会
// 被切走，集中一处后不会出现「某页忘了挂」。
// 名字与 app.go 的 pages.AddPage 一致。
func SetPageVisible(page string, visible bool) {
	visibilityFor(page).markVisible(visible)
}

// pageIsVisible 供页面后台定时器调用：当前页面可见才刷新。
func pageIsVisible(page string) bool {
	return visibilityFor(page).IsVisible()
}
