package view

// subIdent 返回订阅的稳定标识。
//
// 历史配置可能没有稳定 ID（迁移前导入的订阅），此时用名称兜底，
// 与 IPC 调用处 `identifier = sub.ID; if "" then name` 的约定保持一致。
func subIdent(sub *Subscription) string {
	if sub.ID != "" {
		return sub.ID
	}
	return sub.Name
}

// subKeys 提取整份订阅列表的标识，供 listViewState 使用。
//
// 订阅页的滚动/焦点逻辑与规则页完全相同，统一用 listViewState；
// 这里只负责把业务对象映射成标识序列。
func subKeys(subs []Subscription) []string {
	keys := make([]string, len(subs))
	for i := range subs {
		keys[i] = subIdent(&subs[i])
	}
	return keys
}

// indexOfSub 按标识查找订阅下标，不存在返回 -1。
func indexOfSub(subs []Subscription, id string) int {
	return indexOfKey(subKeys(subs), id)
}
