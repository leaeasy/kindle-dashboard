package main

import (
	"fmt"
	"slices"

	"elinkdashboard/plugins"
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

func (l Layout) validate() error {
	seen := map[string]bool{}
	for _, column := range l.columns() {
		for _, id := range column {
			if plugins.Lookup(id) == nil || seen[id] {
				return fmt.Errorf("布局中存在未知或重复的栏目 %q", id)
			}
			seen[id] = true
		}
	}
	if len(seen) != len(plugins.All()) {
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

	for i, ids := range c.Layout.columns() {
		for _, id := range ids {
			plugin := plugins.Lookup(id)
			if plugin != nil {
				columns[i].Widgets = append(columns[i].Widgets, widget{plugin.ID(), plugin.Name(), plugin.Enabled(&c.Plugins)})
			}
		}
	}
	return columns
}
