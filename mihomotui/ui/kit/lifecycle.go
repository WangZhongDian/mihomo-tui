package kit

import (
	"context"

	"github.com/rivo/tview"
)

// Page 带生命周期管理的页面接口
type Page interface {
	tview.Primitive
	Stop()
}

// Shower 可选接口：页面每次被切换为可见时调用（用于刷新数据，避免显示过期缓存）。
type Shower interface {
	OnShow()
}

// PageWrapper 包装 tview.Primitive 并附加生命周期管理
type PageWrapper struct {
	tview.Primitive
	Context context.Context
	Cancel  context.CancelFunc
}

// Stop 停止页面，取消所有后台 goroutine
func (p *PageWrapper) Stop() {
	if p.Cancel != nil {
		p.Cancel()
	}
}
