package plugins

import (
	"elinkdashboard/plugins/calendar"
	"elinkdashboard/plugins/clock"
	"elinkdashboard/plugins/countdown"
	"elinkdashboard/plugins/hitokoto"
	"elinkdashboard/plugins/ntfy"
	"elinkdashboard/plugins/rss"
	"elinkdashboard/plugins/todoist"
	"elinkdashboard/plugins/weather"
	"elinkdashboard/plugins/yearprogress"
)

type Config struct {
	Countdown    countdown.Config    `yaml:"countdown"`
	RSS          rss.Config          `yaml:"rss"`
	Todoist      todoist.Config      `yaml:"todoist"`
	YearProgress yearprogress.Config `yaml:"year_progress"`
	Calendar     calendar.Config     `yaml:"calendar"`
	Hitokoto     hitokoto.Config     `yaml:"hitokoto"`
	Time         clock.Config        `yaml:"time"`
	Weather      weather.Config      `yaml:"weather"`
	Ntfy         ntfy.Config         `yaml:"ntfy"`
}
