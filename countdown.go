package main

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

type CountdownConfig struct {
	Enabled bool
	Events  []CountdownEvent
}

type CountdownEvent struct {
	Name, Date string
}

func (c CountdownConfig) validate() error {
	for i, event := range c.Events {
		date, err := time.Parse(time.DateOnly, event.Date)
		if strings.TrimSpace(event.Name) == "" || err != nil || date.Year() == 0 {
			return fmt.Errorf("第 %d 个倒计时事件须填写名称和有效日期（YYYY-MM-DD）", i+1)
		}
	}
	return nil
}

type countdownDisplay struct {
	CountdownEvent
	Days int64
}

func (c CountdownConfig) upcoming(now time.Time) []countdownDisplay {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	var events []countdownDisplay
	for _, event := range c.Events {
		date, err := time.Parse(time.DateOnly, event.Date)
		if err != nil || date.Before(today) {
			continue
		}
		days := (date.Unix() - today.Unix()) / 86400
		events = append(events, countdownDisplay{CountdownEvent: event, Days: days})
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].Days < events[j].Days })
	return events
}
