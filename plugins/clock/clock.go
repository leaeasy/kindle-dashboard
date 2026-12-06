package clock

import (
	"bufio"
	_ "embed"
	"strings"
	"time"
)

type Config struct {
	Timezone, Format string
	Enabled          bool
}

//go:embed lunar.txt
var months string

func Lunar(now time.Time) string {
	date := now.Format("2006-01-02")
	if now.Year() < 2000 || now.Year() > 2100 {
		return ""
	}
	scanner := bufio.NewScanner(strings.NewReader(months))
	var start, name string
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if fields[0] > date {
			break
		}
		start, name = fields[0], fields[1]
	}
	first, _ := time.Parse("2006-01-02", start)
	day, _ := time.Parse("2006-01-02", date)
	days := strings.Fields("初一 初二 初三 初四 初五 初六 初七 初八 初九 初十 十一 十二 十三 十四 十五 十六 十七 十八 十九 二十 廿一 廿二 廿三 廿四 廿五 廿六 廿七 廿八 廿九 三十")
	idx := int(day.Sub(first).Hours() / 24)
	if idx < 0 || idx >= len(days) {
		return ""
	}
	return "农历" + name + days[idx]
}
