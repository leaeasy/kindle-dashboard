package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"elinkdashboard/internal/httpfetch"
	"elinkdashboard/plugins"
	"elinkdashboard/plugins/calendar"
	"elinkdashboard/plugins/clock"
	"elinkdashboard/plugins/countdown"
	"elinkdashboard/plugins/ntfy"
	"elinkdashboard/plugins/rss"
	"elinkdashboard/plugins/weather"
	"elinkdashboard/plugins/yearprogress"

	"gopkg.in/yaml.v3"
)

func TestAdminSave(t *testing.T) {
	data, err := os.ReadFile("config.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var c Config
	if err = yaml.Unmarshal(data, &c); err != nil {
		t.Fatal(err)
	}
	c.Admin.Password = "test-password"
	c.Plugins.Weather.Enabled = false
	c.Plugins.Ntfy.Enabled = false
	path := filepath.Join(t.TempDir(), "config.yaml")
	a := newApp(path, c, time.UTC)
	form := url.Values{"csrf": {a.csrf}, "refresh": {"37"}, "week_start": {"sunday"}, "calendar": {"on"}, "weather_refresh": {"600"}, "ntfy_refresh": {"60"}, "timezone": {"Asia/Shanghai"}, "format": {"15:04"}, "latitude": {"30"}, "longitude": {"114"}}
	form.Set("layout", "1")
	form["topic_name"] = []string{"家庭提醒", ""}
	form["topic_url"] = []string{"https://ntfy.example/home", ""}
	form.Set("orientation", "portrait")
	form.Set("page_width", "1200")
	form.Set("page_height", "825")
	form["left"] = []string{"ntfy", "calendar", "year_progress", "todoist", "rss", "countdown"}
	form.Set("year_progress", "on")
	form.Set("countdown", "on")
	form["event_name"] = []string{"旅行", ""}
	form["event_date"] = []string{"2099-01-01", ""}
	form["right"] = []string{"weather", "hitokoto", "clock"}
	form.Set("clock", "on")
	post := func() int {
		r := httptest.NewRequest("POST", "/admin", strings.NewReader(form.Encode()))
		r.SetBasicAuth("admin", "test-password")
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		a.admin(w, r)
		return w.Code
	}
	if post() != 303 || a.current().config.Refresh != 37 {
		t.Fatal("valid settings did not take effect")
	}
	form.Set("orientation", "invalid")
	if post() != 400 || a.current().config.Orientation != "portrait" {
		t.Fatal("invalid orientation accepted")
	}
	form.Set("orientation", "portrait")
	form.Set("page_width", "0")
	if post() != 400 || a.current().config.Canvas().Width != 1200 {
		t.Fatal("invalid width accepted")
	}
	form.Set("page_width", "1200")
	form.Set("refresh", "0")
	if post() != 400 || a.current().config.Refresh != 37 {
		t.Fatal("invalid refresh accepted")
	}
	data, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = yaml.Unmarshal(data, &c); err != nil || c.Resolution != (Resolution{Width: 1200, Height: 825}) || c.Orientation != "portrait" || c.Admin.Password != "test-password" || c.Refresh != 37 || c.Plugins.Calendar.WeekStart != "sunday" || !c.Plugins.Calendar.Enabled || c.Plugins.Calendar.HighlightToday {
		t.Fatal("persisted settings differ")
	}
	if len(c.Plugins.Ntfy.Channels) != 1 || c.Plugins.Ntfy.Channels[0] != (ntfy.Topic{Name: "家庭提醒", URL: "https://ntfy.example/home"}) {
		t.Fatal("named topic not persisted")
	}
	if len(c.Plugins.Countdown.Events) != 0 {
		t.Fatal("events embedded in YAML")
	}
	if err := c.loadStorage(path); err != nil {
		t.Fatal(err)
	}
	if !c.Plugins.Countdown.Enabled || len(c.Plugins.Countdown.Events) != 1 || c.Plugins.Countdown.Events[0] != (countdown.Event{Name: "旅行", Date: "2099-01-01"}) {
		t.Fatal("countdown not persisted")
	}
	if strings.Join(c.Layout.Right, ",") != "weather,hitokoto,clock" || !c.Plugins.Time.Enabled {
		t.Fatal("layout not persisted")
	}
	view := httptest.NewRecorder()
	a.dashboard(view, httptest.NewRequest("GET", "/", nil))
	html := view.Body.String()
	if !strings.Contains(html, "年度进度") || !strings.Contains(html, "旅行") {
		t.Fatal("registered widgets did not render through dashboard")
	}

	if !strings.Contains(html, `content="width=825"`) || !strings.Contains(html, "transform:rotate(90deg)") {
		t.Fatal("portrait viewport or page rotation missing")
	}
	right := strings.Index(html, `<section class="right"`)
	month := strings.Index(html, "<caption>")
	clock := strings.Index(html, `<div class="clock">`)
	if month < 0 || month >= right || right >= clock || strings.Contains(html, "<h2>通知</h2>") {
		t.Fatal("dashboard layout differs from saved settings")
	}
	r := httptest.NewRequest("GET", "/admin", nil)
	r.SetBasicAuth("admin", "test-password")
	w := httptest.NewRecorder()
	a.admin(w, r)
	if w.Code != 200 {
		t.Fatalf("GET /admin returned %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), `value="37"`) {
		t.Fatal("saved value missing from form")
	}
}
func TestReferenceDate(t *testing.T) {
	d := time.Date(2026, 12, 5, 21, 5, 0, 0, time.UTC)
	headers, weeks := calendar.Month(d, "sunday")
	if headers[0] != "日" || weeks[0][6] != 5 {
		t.Fatal("Sunday calendar misaligned")
	}
	headers, weeks = calendar.Month(d, "monday")
	if headers[0] != "一" || clock.Lunar(d) != "农历十月廿七" || weeks[0][5] != 5 {
		t.Fatal("reference date mismatch")
	}
}

type quoteTransport func(*http.Request) (*http.Response, error)

func (f quoteTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestQuoteOnDashboardRefresh(t *testing.T) {
	var c Config
	c.Plugins.Hitokoto.Enabled = true
	c.Plugins.Hitokoto.Category = "d"
	a := newApp("", c, time.UTC)
	calls := 0
	original := httpfetch.Client.Transport
	defer func() { httpfetch.Client.Transport = original }()
	httpfetch.Client.Transport = quoteTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host != "v1.hitokoto.cn" || r.URL.Query().Get("c") != "d" {
			t.Fatalf("unexpected request %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"hitokoto":"句子%d"}`, calls)))}, nil
	})
	for i := 1; i <= 2; i++ {
		w := httptest.NewRecorder()
		a.dashboard(w, httptest.NewRequest("GET", "/", nil))
		if !strings.Contains(w.Body.String(), fmt.Sprintf("句子%d", i)) {
			t.Fatal("missing fresh quote")
		}
	}
	c.Plugins.Hitokoto.Enabled = false
	a.activate(c, time.UTC)
	w := httptest.NewRecorder()
	a.dashboard(w, httptest.NewRequest("GET", "/", nil))
	if calls != 2 || strings.Contains(w.Body.String(), "<h2>每日一言") {
		t.Fatal("disabled quote requested or rendered")
	}
}

func TestAdminRequiresPassword(t *testing.T) {
	var c Config
	c.Admin.Password = "test-password"
	a := newApp("", c, time.UTC)
	for _, method := range []string{"GET", "POST"} {
		for _, credentials := range [][2]string{{}, {"admin", "wrong"}, {"other", "test-password"}} {
			r := httptest.NewRequest(method, "/admin", nil)
			if credentials[0] != "" {
				r.SetBasicAuth(credentials[0], credentials[1])
			}
			w := httptest.NewRecorder()
			a.admin(w, r)
			if w.Code != 401 || w.Header().Get("WWW-Authenticate") == "" {
				t.Fatalf("%s unauthorized response: %d", method, w.Code)
			}
		}
	}
	c.Admin.Password = ""
	a.activate(c, time.UTC)
	r := httptest.NewRequest("GET", "/admin", nil)
	r.SetBasicAuth("admin", "")
	w := httptest.NewRecorder()
	a.admin(w, r)
	if w.Code != 503 {
		t.Fatalf("unconfigured password: %d", w.Code)
	}
}

func TestAnnualProgress(t *testing.T) {
	for _, tc := range []struct {
		date        string
		total, left int
		percent     string
	}{
		{"2026-01-01", 365, 365, "0.0"}, {"2024-02-29", 366, 307, "16.1"}, {"2024-12-31", 366, 1, "99.7"},
	} {
		d, err := time.Parse("2006-01-02", tc.date)
		if err != nil {
			t.Fatal(err)
		}
		p := yearprogress.ForYear(d)
		if p.Remaining != tc.left || len(p.Dots) != tc.total || p.Percent != tc.percent || !p.Dots[d.YearDay()-1].Today {
			t.Errorf("incorrect progress for %s", tc.date)
		}
	}
	l := Layout{Left: []string{"ntfy", "weather"}, Right: []string{"calendar", "clock", "hitokoto"}}
	l.upgrade()
	l.upgrade()
	if l.validate() != nil || strings.Join(l.Right, ",") != "calendar,clock,hitokoto,year_progress,todoist,rss,countdown" {
		t.Fatal("layout upgrade failed")
	}
}

func TestSolarTimes(t *testing.T) {
	original := httpfetch.Client.Transport
	defer func() { httpfetch.Client.Transport = original }()
	httpfetch.Client.Transport = quoteTransport(func(r *http.Request) (*http.Response, error) {
		q := r.URL.Query()
		if r.URL.Host == "api.open-meteo.com" && q.Get("hourly") != "precipitation_probability" {
			t.Fatal("missing precipitation forecast parameter")
		}
		if !strings.Contains(q.Get("daily"), "sunrise,sunset") || q.Get("timezone") != "Asia/Shanghai" {
			t.Fatal("missing solar forecast parameters")
		}
		const body = `{"current":{"temperature_2m":18,"relative_humidity_2m":90,"weather_code":0},"daily":{"temperature_2m_max":[25],"temperature_2m_min":[15],"sunrise":["2026-12-05T07:06"],"sunset":["2026-12-05T17:21"]}}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	var c Config
	c.Plugins.Time.Timezone = "Asia/Shanghai"
	c.Plugins.Weather.Precipitation = true
	weather, err := c.Plugins.Weather.Fetch(c.Plugins.Time.Timezone)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	err = page.ExecuteTemplate(&out, "weather", map[string]any{"Config": c, "Weather": weather})
	if err != nil || !strings.Contains(out.String(), "日出 07:06 · 日落 17:21") {
		t.Fatal("solar times not rendered", err)
	}
}

func TestMoonPhase(t *testing.T) {
	for day, want := range map[int]string{6: "新月", 10: "娥眉月", 14: "上弦月", 17: "盈凸月", 21: "满月", 25: "亏凸月", 28: "下弦月", 2: "残月"} {
		got := clock.MoonPhase(time.Date(2000, 1, day, 0, 0, 0, 0, time.UTC))
		if got != want {
			t.Errorf("January %d: got %s, want %s", day, got, want)
		}
	}
}

func TestMultiTopicPolling(t *testing.T) {
	var c Config
	c.Plugins.Ntfy.Topic = "https://ntfy.example/base/one"
	c.Plugins.Ntfy.Topics = []string{" https://ntfy.example/base/two/ ", c.Plugins.Ntfy.Topic}
	c.Plugins.Ntfy.Channels = []ntfy.Topic{{Name: "家庭提醒", URL: "https://ntfy.example/base/two"}}
	original := httpfetch.Client.Transport
	defer func() { httpfetch.Client.Transport = original }()
	httpfetch.Client.Transport = quoteTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/base/one,two/json" || r.URL.Query().Get("poll") != "1" {
			t.Fatal(r.URL)
		}
		body := `{"event":"message","topic":"one","time":1}
{"event":"message","topic":"two","time":2}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	notes, err := c.Plugins.Ntfy.Fetch()
	if err != nil || len(notes) != 2 || notes[0].DisplayName != "家庭提醒" || notes[1].Topic != "one" {
		t.Fatal(notes, err)
	}
	c.Plugins.Ntfy.Topics = []string{"https://other.example/two"}
	if _, err := c.Plugins.Ntfy.SubscriptionURL(); err == nil {
		t.Fatal("mixed servers accepted")
	}
}

func TestTodoistFilter(t *testing.T) {
	t.Setenv("TODOIST_API_TOKEN", "test-token")
	original := httpfetch.Client.Transport
	defer func() { httpfetch.Client.Transport = original }()
	httpfetch.Client.Transport = quoteTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.todoist.com" || r.URL.Path != "/api/v1/tasks/filter" || r.URL.Query().Get("query") != "today | overdue" || r.Header.Get("Authorization") != "Bearer file-token" {
			t.Fatal("unexpected Todoist request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"results":[{"content":"还书","due":{"date":"2026-12-06"}}]}`))}, nil
	})
	var c Config
	if c.Plugins.Todoist.Token() != "test-token" {
		t.Fatal("environment token fallback failed")
	}
	if err := yaml.Unmarshal([]byte("plugins:\n  todoist:\n    api_token: file-token\n"), &c); err != nil {
		t.Fatal(err)
	}
	c.Plugins.Todoist.Filter = "today | overdue"
	tasks, err := c.Plugins.Todoist.Fetch()
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	err = page.ExecuteTemplate(&out, "tasks", map[string]any{"Tasks": tasks})
	if err != nil || !strings.Contains(out.String(), "还书") || !strings.Contains(out.String(), "2026-12-06") {
		t.Fatal("task rendering failed", err)
	}
}

func TestAdjacentNoticeGroups(t *testing.T) {
	notes := []ntfy.Notice{{Topic: "a", DisplayName: "提醒", Message: "一"}, {Topic: "a", DisplayName: "提醒", Message: "二"}, {Topic: "b", DisplayName: "提醒", Message: "三"}, {Topic: "a", DisplayName: "提醒", Message: "四"}}
	groups := ntfy.GroupNotices(notes)
	if len(groups) != 3 || len(groups[0].Messages) != 2 {
		t.Fatal("adjacent topic grouping failed")
	}
	var out strings.Builder
	err := page.ExecuteTemplate(&out, "ntfy", map[string]any{"NoticeGroups": groups})
	if err != nil || strings.Count(out.String(), "<small>提醒</small>") != 3 {
		t.Fatal("group headers incorrect", err)
	}
	last := -1
	for _, n := range notes {
		i := strings.Index(out.String(), n.Message)
		if i <= last {
			t.Fatal("message missing or reordered")
		}
		last = i
	}
}

func TestLandscapeRotations(t *testing.T) {
	for mode, angle := range map[string]string{"landscape_90": "90deg", "landscape_270": "270deg", "portrait": "90deg"} {
		var c Config
		c.Orientation = mode
		c.Resolution = Resolution{Width: 1200, Height: 825}
		var out strings.Builder
		if err := page.Execute(&out, map[string]any{"Config": c}); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "transform:rotate("+angle+")") || !strings.Contains(out.String(), `content="width=825"`) {
			t.Errorf("wrong rotation or viewport for %s", mode)
		}
	}
}

func TestStaleAdminForm(t *testing.T) {
	var c Config
	c.Admin.Password = "test-password"
	a := newApp("", c, time.UTC)
	form := url.Values{"csrf": {"old-token"}, "page_width": {"1200"}, "page_height": {"825"}}
	r := httptest.NewRequest("POST", "/admin", strings.NewReader(form.Encode()))
	r.SetBasicAuth("admin", c.Admin.Password)
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	a.admin(w, r)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), a.csrf) || !strings.Contains(w.Body.String(), "此表单已失效") || a.current().config.Resolution != (Resolution{}) {
		t.Fatal("stale submission did not return a fresh form with current settings")
	}
}

func TestRSSAndAtomSubscriptions(t *testing.T) {
	original := httpfetch.Client.Transport
	t.Cleanup(func() { httpfetch.Client.Transport = original })
	httpfetch.Client.Transport = quoteTransport(func(r *http.Request) (*http.Response, error) {
		if !strings.Contains(r.Header.Get("Accept"), "application/rss+xml") || !strings.Contains(r.Header.Get("User-Agent"), "Firefox/128.0") {
			t.Fatal("missing RSS request headers")
		}
		fixtures := map[string]string{
			"/rss":  `<rss><channel><title>RSS 来源</title><item><title>较早的文章</title><link>/older</link><pubDate>Sat, 05 Dec 2026 12:00:00 GMT</pubDate></item></channel></rss>`,
			"/atom": `<feed xmlns="http://www.w3.org/2005/Atom"><title>Atom 来源</title><entry><title>较新的文章</title><link rel="self" href="/atom"/><link href="/newer"/><updated>2026-12-06T12:00:00Z</updated></entry></feed>`,
		}
		status := 200
		body, ok := fixtures[r.URL.Path]
		if !ok {
			status = 404
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	c := Config{Plugins: plugins.Config{RSS: rss.Config{URLs: []string{"https://example.com/rss", "https://example.com/atom", "https://example.com/missing"}}}}
	cache := make(rss.Cache)
	result, updated := c.Plugins.RSS.Fetch(cache)
	if !updated || result.Failed != 1 || len(result.Entries) != 2 || result.Entries[0].URL != "https://example.com/newer" || result.Entries[1].Source != "RSS 来源" {
		t.Fatalf("unexpected RSS result: %+v", result)
	}
	path := filepath.Join(t.TempDir(), "rss-cache.json")
	if err := rss.SaveCache(path, cache); err != nil {
		t.Fatal(err)
	}
	c.Plugins.RSS.URLs = []string{"https://example.com/rss", "https://example.com/missing"}
	httpfetch.Client.Transport = quoteTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	result, updated = c.Plugins.RSS.Fetch(rss.LoadCache(path))
	if updated || result.Failed != 2 || len(result.Entries) != 1 || result.Entries[0].Source != "RSS 来源" {
		t.Fatalf("cached source lost or removed source shown: %+v", result)
	}

}

func TestHourlyPrecipitationAcrossMidnight(t *testing.T) {
	zero, rain := 0, 70
	forecast := weather.PrecipitationForecast{
		Times:         []string{"2026-12-06T22:00", "2026-12-06T23:00", "2026-12-07T00:00", "2026-12-07T01:00", "2026-12-07T05:00"},
		Probabilities: []*int{&rain, &zero, &rain, nil, &rain},
	}
	loc := time.FixedZone("UTC+8", 8*3600)
	hours := forecast.NextSixHours(time.Date(2026, 12, 6, 22, 30, 0, 0, loc))
	if len(hours) != 2 || hours[0] != (weather.PrecipitationHour{Time: "23:00", Probability: 0}) || hours[1] != (weather.PrecipitationHour{Time: "00:00", Probability: 70}) {
		t.Fatalf("unexpected hours: %+v", hours)
	}
	var out strings.Builder
	var c Config
	c.Plugins.Weather.Precipitation = true
	if err := page.ExecuteTemplate(&out, "weather", map[string]any{"Config": c, "Weather": weather.Weather{}, "Precipitation": hours}); err != nil || !strings.Contains(out.String(), "width:70%") || !strings.Contains(out.String(), "00:00") {
		t.Fatal("forecast missing", err)
	}
}

func TestCountdownDates(t *testing.T) {
	c := countdown.Config{Events: []countdown.Event{{"稍后", "2027-01-01"}, {"已过", "2026-12-04"}, {"今天的事件", "2026-12-05"}}}
	local := time.FixedZone("UTC+8", 8*3600)
	now := time.Date(2026, 12, 4, 16, 15, 0, 0, time.UTC).In(local)
	events := c.Upcoming(now)
	if len(events) != 2 || events[0].Days != 0 || events[1].Days != 27 {
		t.Fatalf("wrong countdown: %+v", events)
	}
	c.Events[0].Date = "2027-02-29"
	if c.Validate() == nil {
		t.Fatal("invalid date accepted")
	}
}
