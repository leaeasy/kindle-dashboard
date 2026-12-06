package plugins

import (
	"fmt"
	"html/template"
	"strings"
)

type Plugin interface {
	ID() string
	Name() string
	Enabled(*Config) bool
	SetEnabled(*Config, bool)
	WidgetTemplate() string
	SettingsTemplate() string
}

type registration struct {
	id, name, widget, settings string
	enabled                    func(*Config) *bool
}

func (p registration) ID() string                         { return p.id }
func (p registration) Name() string                       { return p.name }
func (p registration) Enabled(c *Config) bool             { return *p.enabled(c) }
func (p registration) SetEnabled(c *Config, enabled bool) { *p.enabled(c) = enabled }
func (p registration) WidgetTemplate() string             { return p.widget }
func (p registration) SettingsTemplate() string           { return p.settings }

var registry = []Plugin{
	registration{"clock", "时间与日期", "clock", "clock-settings", func(c *Config) *bool { return &c.Time.Enabled }},
	registration{"calendar", "月历", "calendar", "calendar-settings", func(c *Config) *bool { return &c.Calendar.Enabled }},
	registration{"weather", "天气", "weather", "weather-settings", func(c *Config) *bool { return &c.Weather.Enabled }},
	registration{"hitokoto", "每日一言", "hitokoto", "hitokoto-settings", func(c *Config) *bool { return &c.Hitokoto.Enabled }},
	registration{"todoist", "待办事项", "tasks", "todoist-settings", func(c *Config) *bool { return &c.Todoist.Enabled }},
	registration{"countdown", "事件倒计时", "countdown", "countdown-settings", func(c *Config) *bool { return &c.Countdown.Enabled }},
	registration{"rss", "RSS 订阅", "rss", "rss-settings", func(c *Config) *bool { return &c.RSS.Enabled }},
	registration{"ntfy", "通知", "ntfy", "ntfy-settings", func(c *Config) *bool { return &c.Ntfy.Enabled }},
	registration{"year_progress", "年度进度", "year-progress", "", func(c *Config) *bool { return &c.YearProgress.Enabled }},
}

func All() []Plugin { return append([]Plugin(nil), registry...) }

func Lookup(id string) Plugin {
	for _, p := range registry {
		if p.ID() == id {
			return p
		}
	}
	return nil
}

func parseDispatch(page *template.Template, filename string) (*template.Template, error) {
	var source strings.Builder
	switch filename {
	case "widget.html":
		source.WriteString(`{{define "plugin-widget"}}`)
		for _, p := range registry {
			if page.Lookup(p.WidgetTemplate()) == nil {
				return nil, fmt.Errorf("missing widget for plugin %s", p.ID())
			}
			fmt.Fprintf(&source, `{{if eq .ID %q}}{{template %q .Page}}{{end}}`, p.ID(), p.WidgetTemplate())
		}
	case "settings.html":
		source.WriteString(`{{define "plugin-settings"}}`)
		for _, p := range registry {
			if name := p.SettingsTemplate(); name != "" {
				if page.Lookup(name) == nil {
					return nil, fmt.Errorf("missing settings for plugin %s", p.ID())
				}
				fmt.Fprintf(&source, `{{template %q .}}`, name)
			}
		}
	default:
		return nil, fmt.Errorf("unknown plugin template file %q", filename)
	}
	source.WriteString(`{{end}}`)
	return page.Parse(source.String())
}

type widgetContext struct {
	ID   string
	Page any
}
