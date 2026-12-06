package countdown

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

type Config struct {
	Enabled bool
	Events  []Event `yaml:"-"`
}

type Event struct {
	Name string `json:"name"`
	Date string `json:"date"`
}

func (c Config) Validate() error {
	for i, event := range c.Events {
		date, err := time.Parse(time.DateOnly, event.Date)
		if strings.TrimSpace(event.Name) == "" || err != nil || date.Year() == 0 {
			return fmt.Errorf("第 %d 个倒计时事件须填写名称和有效日期（YYYY-MM-DD）", i+1)
		}
	}
	return nil
}

type Display struct {
	Event
	Days int64
}

func (c Config) Upcoming(now time.Time) []Display {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	var events []Display
	for _, event := range c.Events {
		date, err := time.Parse(time.DateOnly, event.Date)
		if err != nil || date.Before(today) {
			continue
		}
		days := (date.Unix() - today.Unix()) / 86400
		events = append(events, Display{Event: event, Days: days})
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].Days < events[j].Days })
	return events
}
