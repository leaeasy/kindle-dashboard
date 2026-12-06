package yearprogress

import (
	"fmt"
	"time"
)

type yearDot struct {
	X, Y        int
	Past, Today bool
}
type Progress struct {
	Year, Remaining int
	Percent         string
	Dots            []yearDot
}

// Each row is a month. Work in civil dates so DST cannot shorten a day.
func ForYear(now time.Time) Progress {
	year := now.Year()
	total := time.Date(year, 12, 31, 0, 0, 0, 0, time.UTC).YearDay()
	elapsed := now.YearDay() - 1
	p := Progress{Year: year, Remaining: total - elapsed, Percent: fmt.Sprintf("%.1f", 100*float64(elapsed)/float64(total)), Dots: make([]yearDot, 0, total)}
	date := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < total; i++ {
		p.Dots = append(p.Dots, yearDot{X: 5 + 10*(date.Day()-1), Y: 5 + 10*(int(date.Month())-1), Past: i < elapsed, Today: i == elapsed})
		date = date.AddDate(0, 0, 1)
	}
	return p
}

type Config struct{ Enabled bool }
