package main

import (
	"fmt"
	"slices"
)

type Layout struct {
	Left  []string
	Right []string
}

func (l Layout) columns() [2][]string {
	if l.Left == nil && l.Right == nil {
		return [2][]string{{"clock", "weather", "hitokoto"}, {"calendar", "year_progress", "ntfy", "todoist", "rss", "countdown"}}
	}
	return [2][]string{l.Left, l.Right}
}

// Existing layouts retain their order when new widgets are added.
func (l *Layout) upgrade() {
	if len(l.Left)+len(l.Right) == 5 && !slices.Contains(l.Left, "year_progress") && !slices.Contains(l.Right, "year_progress") {
		l.Right = append(l.Right, "year_progress")
	}
	if len(l.Left)+len(l.Right) == 6 && !slices.Contains(l.Left, "todoist") && !slices.Contains(l.Right, "todoist") {
		l.Right = append(l.Right, "todoist")
	}
	if len(l.Left)+len(l.Right) == 7 && !slices.Contains(l.Left, "rss") && !slices.Contains(l.Right, "rss") {
		l.Right = append(l.Right, "rss")
	}
	if len(l.Left)+len(l.Right) == 8 && !slices.Contains(l.Left, "countdown") && !slices.Contains(l.Right, "countdown") {
		l.Right = append(l.Right, "countdown")
	}
}

var widgetNames = map[string]string{"countdown": "事件倒计时", "rss": "RSS 订阅", "todoist": "待办事项", "year_progress": "年度进度", "clock": "时间与日期", "weather": "天气", "hitokoto": "每日一言", "calendar": "月历", "ntfy": "通知"}

func (l Layout) validate() error {
	seen := map[string]bool{}
	for _, column := range l.columns() {
		for _, id := range column {
			if widgetNames[id] == "" || seen[id] {
				return fmt.Errorf("布局中存在未知或重复的栏目 %q", id)
			}
			seen[id] = true
		}
	}
	if len(seen) != len(widgetNames) {
		return fmt.Errorf("每个栏目都应放在左栏或右栏")
	}
	return nil
}

type widget struct {
	ID, Name string
	Enabled  bool
}
type column struct {
	ID, Name string
	Widgets  []widget
}

func (c Config) columns() []column {
	columns := []column{{ID: "left", Name: "左栏"}, {ID: "right", Name: "右栏"}}
	enabled := map[string]bool{"countdown": c.Plugins.Countdown.Enabled, "rss": c.Plugins.RSS.Enabled, "todoist": c.Plugins.Todoist.Enabled, "year_progress": c.Plugins.YearProgress.Enabled, "clock": c.Plugins.Time.Enabled, "weather": c.Plugins.Weather.Enabled, "calendar": c.Plugins.Calendar.Enabled, "ntfy": c.Plugins.Ntfy.Enabled, "hitokoto": c.Plugins.Hitokoto.Enabled}
	for i, ids := range c.Layout.columns() {
		for _, id := range ids {
			columns[i].Widgets = append(columns[i].Widgets, widget{id, widgetNames[id], enabled[id]})
		}
	}
	return columns
}
