package main

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"

	"gopkg.in/yaml.v3"
)

//go:embed dashboard.html
var markup string

//go:embed lunar.txt
var months string
var page = template.Must(template.New("dashboard").Parse(markup))

type Quote struct {
	Text   string `json:"hitokoto"`
	Source string `json:"from"`
	Author string `json:"from_who"`
}

func fetchQuote(ctx context.Context, category string) Quote {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	query := url.Values{"max_length": {"32"}}
	if category != "" {
		query.Set("c", category)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://v1.hitokoto.cn/?"+query.Encode(), nil)
	if err != nil {
		return Quote{}
	}
	resp, err := client.Do(req)
	if err != nil {
		return Quote{}
	}
	defer resp.Body.Close()
	var q Quote
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&q) != nil {
		return Quote{}
	}
	return q
}

type CalendarConfig struct {
	Enabled        bool
	WeekStart      string `yaml:"week_start"`
	HighlightToday bool   `yaml:"highlight_today"`
}

type NtfyTopic struct {
	Name string `yaml:"name,omitempty"`
	URL  string `yaml:"url"`
}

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
	Countdown   CountdownConfig
	RSS         RSSConfig `yaml:"rss"`
	Orientation string    `yaml:"orientation"`
	Resolution  Resolution
	Todoist     struct {
		APIToken string `yaml:"api_token"`
		Enabled  bool
		Filter   string
	}
	YearProgress struct{ Enabled bool } `yaml:"year_progress"`
	Admin        struct{ Password string }
	Layout       Layout
	Calendar     CalendarConfig
	Hitokoto     struct {
		Enabled  bool
		Category string
	}
	Listen  string
	Refresh int `yaml:"refresh_seconds"`
	Time    struct {
		Timezone, Format string
		Enabled          bool
	}
	Weather struct {
		Enabled             bool
		City                string
		Latitude, Longitude float64
		Refresh             int `yaml:"refresh_seconds"`
	}
	Ntfy struct {
		Enabled  bool
		Topic    string      `yaml:"topic_url,omitempty"`
		Topics   []string    `yaml:"topic_urls,omitempty"`
		Channels []NtfyTopic `yaml:"topics,omitempty"`
		TokenEnv string      `yaml:"token_env"`
		Refresh  int         `yaml:"refresh_seconds"`
	}
}
type Notice struct {
	Event, Title, Message, Topic string
	DisplayName                  string `json:"-"`
	Time                         int64
}
type noticeGroup struct {
	Name     string
	Messages []Notice
}

func groupNotices(notes []Notice) []noticeGroup {
	var groups []noticeGroup
	for i, n := range notes {
		if i == 0 || n.Topic != notes[i-1].Topic {
			name := n.DisplayName
			if name == "" {
				name = n.Topic
			}
			groups = append(groups, noticeGroup{Name: name})
		}
		group := &groups[len(groups)-1]
		group.Messages = append(group.Messages, n)
	}
	return groups
}

type Weather struct {
	Temp, Condition, Detail, Sunrise, Sunset string
	Hourly                                   precipitationForecast
}

const forecastTimeLayout = "2006-01-02T15:04"

type precipitationForecast struct {
	Times         []string `json:"time"`
	Probabilities []*int   `json:"precipitation_probability"`
}

type precipitationHour struct {
	Time        string
	Probability int
}

func (p precipitationForecast) nextSixHours(now time.Time) []precipitationHour {
	var hours []precipitationHour
	end := now.Add(6 * time.Hour)
	for i, stamp := range p.Times {
		if i >= len(p.Probabilities) {
			break
		}
		chance := p.Probabilities[i]
		if chance == nil || *chance < 0 || *chance > 100 {
			continue
		}
		at, err := time.ParseInLocation(forecastTimeLayout, stamp, now.Location())
		if err != nil || !at.After(now) || at.After(end) {
			continue
		}
		hours = append(hours, precipitationHour{Time: at.Format("15:04"), Probability: *chance})
	}
	return hours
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

var client = http.Client{Timeout: 10 * time.Second}

func request(address, token string) (io.ReadCloser, error) {
	req, err := http.NewRequest("GET", address, nil)
	if err != nil {
		return nil, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return requestBody(req)
}

func requestBody(req *http.Request) (io.ReadCloser, error) {
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return resp.Body, nil
}
func (c Config) weather() (Weather, error) {
	q := url.Values{"latitude": {fmt.Sprint(c.Weather.Latitude)}, "longitude": {fmt.Sprint(c.Weather.Longitude)}, "timezone": {c.Time.Timezone}, "current": {"temperature_2m,relative_humidity_2m,weather_code"}, "daily": {"temperature_2m_max,temperature_2m_min,sunrise,sunset"}, "forecast_days": {"2"}, "hourly": {"precipitation_probability"}}
	body, err := request("https://api.open-meteo.com/v1/forecast?"+q.Encode(), "")
	if err != nil {
		return Weather{}, err
	}
	defer body.Close()
	var result struct {
		Hourly  precipitationForecast
		Current struct {
			Temp *float64 `json:"temperature_2m"`
			Hum  *int     `json:"relative_humidity_2m"`
			Code *int     `json:"weather_code"`
		}
		Daily struct {
			Sunrise []string   `json:"sunrise"`
			Sunset  []string   `json:"sunset"`
			Max     []*float64 `json:"temperature_2m_max"`
			Min     []*float64 `json:"temperature_2m_min"`
		}
	}
	if err = json.NewDecoder(body).Decode(&result); err != nil {
		return Weather{}, err
	}
	v, d := result.Current, result.Daily
	if v.Temp == nil || v.Hum == nil || v.Code == nil || len(d.Max) == 0 || len(d.Min) == 0 || d.Max[0] == nil || d.Min[0] == nil {
		return Weather{}, fmt.Errorf("天气数据缺失")
	}
	conditions := map[int]string{0: "晴", 1: "大部晴朗", 2: "多云", 3: "阴", 45: "雾", 48: "雾凇", 51: "毛毛雨", 53: "毛毛雨", 55: "毛毛雨", 56: "冻毛毛雨", 57: "冻毛毛雨", 61: "小雨", 63: "中雨", 65: "大雨", 66: "冻雨", 67: "冻雨", 71: "小雪", 73: "中雪", 75: "大雪", 77: "雪粒", 80: "阵雨", 81: "阵雨", 82: "强阵雨", 85: "阵雪", 86: "强阵雪", 95: "雷暴", 96: "雷暴伴冰雹", 99: "雷暴伴冰雹"}
	return Weather{Temp: fmt.Sprintf("%.0f°C", *v.Temp), Condition: conditions[*v.Code], Detail: fmt.Sprintf("最高 %.0f°C / 最低 %.0f°C · 湿度 %d%%", *d.Max[0], *d.Min[0], *v.Hum), Sunrise: solarTime(d.Sunrise), Sunset: solarTime(d.Sunset), Hourly: result.Hourly}, nil
}

// Open-Meteo returns local timestamps for the requested timezone.
func solarTime(events []string) string {
	if len(events) == 0 {
		return ""
	}
	t, err := time.Parse(forecastTimeLayout, events[0])
	if err != nil {
		return ""
	}
	return t.Format("15:04")
}

// NamedTopics merges older URL-only settings with named entries.
func (c Config) NamedTopics() []NtfyTopic {
	var topics []NtfyTopic
	indices := make(map[string]int)
	var entries []NtfyTopic
	for _, raw := range append([]string{c.Ntfy.Topic}, c.Ntfy.Topics...) {
		entries = append(entries, NtfyTopic{URL: raw})
	}
	for _, topic := range append(entries, c.Ntfy.Channels...) {
		topic.URL = strings.TrimRight(strings.TrimSpace(topic.URL), "/")
		topic.Name = strings.TrimSpace(topic.Name)
		if topic.URL == "" && topic.Name == "" {
			continue
		}
		if i, ok := indices[topic.URL]; ok {
			if topic.Name != "" {
				topics[i].Name = topic.Name
			}
			continue
		}
		indices[topic.URL] = len(topics)
		topics = append(topics, topic)
	}
	return topics
}

// ntfy accepts comma-separated topics on a single polling request.
func (c Config) subscriptionURL() (string, error) {
	var base string
	var names []string
	for _, topic := range c.NamedTopics() {
		u, err := url.Parse(topic.URL)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") == "" {
			return "", fmt.Errorf("请填写完整的 ntfy 主题地址")
		}
		path := u.EscapedPath()
		i := strings.LastIndexByte(path, '/')
		name := path[i+1:]
		prefix := u.Scheme + "://" + u.Host + path[:i]
		if base != "" && base != prefix {
			return "", fmt.Errorf("多个主题须使用同一 ntfy 服务地址")
		}
		base = prefix
		names = append(names, name)
	}
	if len(names) == 0 {
		return "", fmt.Errorf("请至少填写一个 ntfy 主题地址")
	}
	return base + "/" + strings.Join(names, ",") + "/json?poll=1&since=24h", nil
}

func (c Config) notices() ([]Notice, error) {
	address, err := c.subscriptionURL()
	if err != nil {
		return nil, err
	}
	body, err := request(address, os.Getenv(c.Ntfy.TokenEnv))
	if err != nil {
		return nil, err
	}
	defer body.Close()
	labels := map[string]string{}
	for _, topic := range c.NamedTopics() {
		if topic.Name != "" {
			u, _ := url.Parse(topic.URL) // validated by subscriptionURL above
			labels[u.Path[strings.LastIndexByte(u.Path, '/')+1:]] = topic.Name
		}
	}
	var notes []Notice
	dec := json.NewDecoder(body)
	for {
		var n Notice
		err := dec.Decode(&n)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if n.Event == "message" {
			n.DisplayName = labels[n.Topic]
			notes = append(notes, n)
		}
	}
	sort.SliceStable(notes, func(i, j int) bool { return notes[i].Time > notes[j].Time })
	if len(notes) > 4 {
		notes = notes[:4]
	}
	return notes, nil
}
func lunar(now time.Time) string {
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
func calendar(now time.Time, weekStart string) ([]string, [][]int) {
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
func main() {
	path := flag.String("config", "config.yaml", "YAML 配置文件")
	flag.Parse()
	file, err := os.Open(*path)
	if err != nil {
		log.Fatal(err)
	}
	var c Config
	c.Orientation = "landscape"
	c.Todoist.Filter = "today | overdue"
	c.YearProgress.Enabled = true
	c.Time.Enabled = true
	c.Calendar = CalendarConfig{Enabled: true, WeekStart: "monday", HighlightToday: true}
	c.Hitokoto.Enabled = true
	c.Hitokoto.Category = "d"
	dec := yaml.NewDecoder(file)
	dec.KnownFields(true)
	err = dec.Decode(&c)
	c.Layout.upgrade()
	file.Close()
	if err != nil {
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
	var q Quote
	if c.Hitokoto.Enabled {
		q = fetchQuote(r.Context(), c.Hitokoto.Category)
	}
	now := time.Now().In(state.loc)
	v, ws := state.weather.read()
	n, ns := state.notes.read()
	tasks, ts := state.tasks.read()
	rss, rssStatus := state.rss.read()
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	headers, weeks := calendar(now, c.Calendar.WeekStart)
	var annual yearProgress
	if c.YearProgress.Enabled {
		annual = progressForYear(now)
	}
	err := page.Execute(w, map[string]any{"CountdownEvents": c.Countdown.upcoming(now), "RSS": rss, "RSSStatus": rssStatus, "Tasks": tasks, "TaskStatus": ts, "Annual": annual, "Columns": c.columns(), "Quote": q, "Config": c, "Clock": now.Format(c.Time.Format), "Date": now.Format("2006年1月2日"), "Month": now.Format("2006年1月"), "Weekday": string([]rune("日一二三四五六")[now.Weekday()]), "Today": now.Day(), "Headers": headers, "Weeks": weeks, "Lunar": lunar(now), "MoonPhase": moonPhase(now), "Weather": v, "Precipitation": v.Hourly.nextSixHours(now), "WeatherStatus": ws, "NoticeGroups": groupNotices(n), "NoteStatus": ns})
	if err != nil {
		log.Print(err)
	}
}
