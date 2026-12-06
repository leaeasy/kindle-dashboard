package clock

import (
	"math"
	"time"
)

// Estimate the phase at local noon using the mean synodic month and the
// 2000-01-06 new moon in NASA's phase catalog.
func MoonPhase(now time.Time) string {
	noon := time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, now.Location())
	epoch := time.Date(2000, 1, 6, 18, 14, 0, 0, time.UTC)
	cycles := float64(noon.Unix()-epoch.Unix()) / (86400 * 29.530588)
	fraction := cycles - math.Floor(cycles)
	names := [...]string{"新月", "娥眉月", "上弦月", "盈凸月", "满月", "亏凸月", "下弦月", "残月"}
	return names[int(math.Round(fraction*8))%len(names)]
}
