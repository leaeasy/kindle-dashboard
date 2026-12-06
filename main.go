package main

import (
	_ "embed"
	"flag"
	"html/template"
	"log"
	"net/http"
	"os"
	"sync"
	"time"
	_ "time/tzdata"

	"elinkdashboard/plugins"
	"elinkdashboard/plugins/calendar"
	"elinkdashboard/plugins/clock"
	"elinkdashboard/plugins/hitokoto"
	"elinkdashboard/plugins/ntfy"
	"elinkdashboard/plugins/yearprogress"

	"gopkg.in/yaml.v3"
)

//go:embed dashboard.html
var markup string

var page = template.Must(plugins.ParseTemplates(template.New("dashboard"), "widget.html", markup))

type Resolution struct {
	Width, Height int
}

func (c Config) Canvas() Resolution {
	size := c.Resolution
	if size.Width == 0 {
		size.Width = 1448
	}
	if size.Height == 0 {
		size.Height = 1072
	}
	return size
}

type Config struct {
	DataDir     string `yaml:"data_dir,omitempty"`
	Orientation string `yaml:"orientation"`
	Resolution  Resolution
	Admin       struct{ Password string }
	Layout      Layout
	Listen      string
	Refresh     int            `yaml:"refresh_seconds"`
	Plugins     plugins.Config `yaml:"plugins"`
}

type feed[T any] struct {
	sync.RWMutex
	value  T
	status string
}

func (f *feed[T]) poll(done <-chan struct{}, seconds int, fetch func() (T, error)) {
	for {
		value, err := fetch()
		f.Lock()
		if err != nil {
			f.status = "更新失败"
		} else {
			f.value = value
			f.status = ""
		}
		f.Unlock()
		select {
		case <-done:
			return
		case <-time.After(time.Duration(seconds) * time.Second):
		}
	}
}
func (f *feed[T]) read() (T, string) { f.RLock(); defer f.RUnlock(); return f.value, f.status }

func main() {
	path := flag.String("config", "config.yaml", "YAML 配置文件")
	flag.Parse()
	file, err := os.Open(*path)
	if err != nil {
		log.Fatal(err)
	}
	var c Config
	c.Plugins.Weather.Precipitation = true
	c.Orientation = "landscape"
	c.Plugins.Todoist.Filter = "today | overdue"
	c.Plugins.YearProgress.Enabled = true
	c.Plugins.Time.Enabled = true
	c.Plugins.Calendar = calendar.Config{Enabled: true, WeekStart: "monday", HighlightToday: true}
	c.Plugins.Hitokoto.Enabled = true
	c.Plugins.Hitokoto.Category = "d"
	dec := yaml.NewDecoder(file)
	dec.KnownFields(true)
	err = dec.Decode(&c)
	c.Layout.upgrade()
	file.Close()
	if err != nil {
		log.Fatal(err)
	}
	if err := c.loadStorage(*path); err != nil {
		log.Fatal(err)
	}
	loc, err := validate(c)
	if err != nil {
		log.Fatal(err)
	}
	app := newApp(*path, c, loc)
	http.HandleFunc("/admin", app.admin)
	http.HandleFunc("/", app.dashboard)
	log.Printf("监听 %s", c.Listen)
	log.Fatal(http.ListenAndServe(c.Listen, nil))
}

func (app *application) dashboard(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	state := app.current()
	c := state.config
	var q hitokoto.Quote
	if c.Plugins.Hitokoto.Enabled {
		q = c.Plugins.Hitokoto.Fetch(r.Context())
	}
	now := time.Now().In(state.loc)
	v, ws := state.weather.read()
	n, ns := state.notes.read()
	tasks, ts := state.tasks.read()
	rss, rssStatus := state.rss.read()
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	headers, weeks := calendar.Month(now, c.Plugins.Calendar.WeekStart)
	var annual yearprogress.Progress
	if c.Plugins.YearProgress.Enabled {
		annual = yearprogress.ForYear(now)
	}
	err := page.Execute(w, map[string]any{"CountdownEvents": c.Plugins.Countdown.Upcoming(now), "RSS": rss, "RSSStatus": rssStatus, "Tasks": tasks, "TaskStatus": ts, "Annual": annual, "Columns": c.columns(), "Quote": q, "Config": c, "Clock": now.Format(c.Plugins.Time.Format), "Date": now.Format("2006年1月2日"), "Month": now.Format("2006年1月"), "Weekday": string([]rune("日一二三四五六")[now.Weekday()]), "Today": now.Day(), "Headers": headers, "Weeks": weeks, "Lunar": clock.Lunar(now), "MoonPhase": clock.MoonPhase(now), "Weather": v, "Precipitation": v.Hourly.NextSixHours(now), "WeatherStatus": ws, "NoticeGroups": ntfy.GroupNotices(n), "NoteStatus": ns})
	if err != nil {
		log.Print(err)
	}
}
