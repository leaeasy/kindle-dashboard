package calendar

import (
	"strings"
	"time"
)

type Config struct {
	Enabled        bool
	WeekStart      string `yaml:"week_start"`
	HighlightToday bool   `yaml:"highlight_today"`
}

func Month(now time.Time, weekStart string) ([]string, [][]int) {
	first := time.Date(now.Year(), now.Month(), 1, 12, 0, 0, 0, now.Location())
	start := time.Monday
	if weekStart == "sunday" {
		start = time.Sunday
	}
	labels := strings.Split("日一二三四五六", "")
	headers := append(labels[start:], labels[:start]...)
	offset := (int(first.Weekday()) - int(start) + 7) % 7
	var weeks [][]int
	for day := 1; day <= first.AddDate(0, 1, -1).Day(); day++ {
		pos := (offset + day - 1) % 7
		if day == 1 || pos == 0 {
			weeks = append(weeks, make([]int, 7))
		}
		weeks[len(weeks)-1][pos] = day
	}
	return headers, weeks
}
