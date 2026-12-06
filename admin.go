package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"elinkdashboard/internal/storage"
	"elinkdashboard/plugins/countdown"
	"elinkdashboard/plugins/ntfy"
	"elinkdashboard/plugins/rss"
	"elinkdashboard/plugins/todoist"
	"elinkdashboard/plugins/weather"

	"gopkg.in/yaml.v3"
)

//go:embed admin.html
var adminHTML string
var adminPage = template.Must(template.New("settings").Parse(adminHTML))

type snapshot struct {
	config  Config
	loc     *time.Location
	weather feed[weather.Weather]
	notes   feed[[]ntfy.Notice]
	tasks   feed[[]todoist.Task]
	rss     feed[rss.Result]
	done    chan struct{}
}
type application struct {
	mu         sync.RWMutex
	rssMu      sync.Mutex
	state      *snapshot
	path, csrf string
}

func secret() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		log.Fatal(err)
	}
	return hex.EncodeToString(b)
}
func newApp(path string, c Config, loc *time.Location) *application {
	a := &application{path: path, csrf: secret()}
	a.activate(c, loc)
	return a
}
func (a *application) activate(c Config, loc *time.Location) {
	s := &snapshot{config: c, loc: loc, done: make(chan struct{})}
	s.weather.status = "正在更新"
	s.notes.status = "正在更新"
	if a.state != nil {
		close(a.state.done)
	}
	a.state = s
	if c.Plugins.RSS.Enabled {
		s.rss.status = "正在更新"
		path := filepath.Join(c.storageDir(a.path), "rss-cache.json")
		cache := rss.LoadCache(path)
		s.rss.value.Entries = c.Plugins.RSS.CachedEntries(cache)
		firstPoll := true
		go s.rss.poll(s.done, c.Plugins.RSS.Interval(), func() (rss.Result, error) {
			a.rssMu.Lock()
			defer a.rssMu.Unlock()
			select {
			case <-s.done:
				return rss.Result{}, nil
			default:
			}
			if firstPoll {
				cache = rss.LoadCache(path)
				firstPoll = false
			}
			result, updated := c.Plugins.RSS.Fetch(cache)
			select {
			case <-s.done:
				return result, nil
			default:
			}
			if updated {
				if err := rss.SaveCache(path, cache); err != nil {
					log.Printf("RSS: 无法保存缓存: %v", err)
				}
			}
			return result, nil
		})
	}
	if c.Plugins.Todoist.Enabled {
		if c.Plugins.Todoist.Token() == "" {
			s.tasks.status = "请在配置文件中设置 plugins.todoist.api_token"
		} else {
			s.tasks.status = "正在更新"
			go s.tasks.poll(s.done, c.Refresh, c.Plugins.Todoist.Fetch)
		}
	}
	if c.Plugins.Weather.Enabled {
		go s.weather.poll(s.done, c.Plugins.Weather.Refresh, func() (weather.Weather, error) { return c.Plugins.Weather.Fetch(c.Plugins.Time.Timezone) })
	}
	if c.Plugins.Ntfy.Enabled {
		go s.notes.poll(s.done, c.Plugins.Ntfy.Refresh, c.Plugins.Ntfy.Fetch)
	}
}
func (a *application) current() *snapshot { a.mu.RLock(); defer a.mu.RUnlock(); return a.state }
func validate(c Config) (*time.Location, error) {
	if c.Resolution.Width < 0 || c.Resolution.Height < 0 {
		return nil, fmt.Errorf("页面宽度和高度须为正整数")
	}
	switch c.Orientation {
	case "landscape", "landscape_90", "landscape_270", "portrait", "auto":
	default:
		return nil, fmt.Errorf("主页方向请选择横屏、竖屏或自动")
	}
	if err := c.Plugins.Countdown.Validate(); err != nil {
		return nil, err
	}
	if err := c.Layout.validate(); err != nil {
		return nil, err
	}
	for _, v := range []int{c.Refresh, c.Plugins.Weather.Refresh, c.Plugins.Ntfy.Refresh} {
		if v < 1 || int64(v) > int64(math.MaxInt64)/int64(time.Second) {
			return nil, fmt.Errorf("各项刷新间隔须为有效的正整数秒")
		}
	}
	if c.Listen == "" || c.Plugins.Time.Format == "" || c.Plugins.Time.Timezone == "" {
		return nil, fmt.Errorf("请填写监听地址、时间格式和时区")
	}
	if c.Plugins.Weather.Enabled && (strings.TrimSpace(c.Plugins.Weather.City) == "" || math.IsNaN(c.Plugins.Weather.Latitude) || math.IsNaN(c.Plugins.Weather.Longitude) || math.Abs(c.Plugins.Weather.Latitude) > 90 || math.Abs(c.Plugins.Weather.Longitude) > 180) {
		return nil, fmt.Errorf("请检查城市名称及经纬度")
	}
	if c.Plugins.Calendar.WeekStart != "monday" && c.Plugins.Calendar.WeekStart != "sunday" {
		return nil, fmt.Errorf("每周起始日请选择周一或周日")
	}
	if v := c.Plugins.Hitokoto.Category; v != "" && v != "d" && v != "i" {
		return nil, fmt.Errorf("请选择有效的一言类别")
	}
	if c.Plugins.RSS.Enabled && len(c.Plugins.RSS.URLs) == 0 {
		return nil, fmt.Errorf("请填写至少一个 RSS 订阅地址")
	}
	if c.Plugins.RSS.Refresh < 0 || int64(c.Plugins.RSS.Refresh) > int64(math.MaxInt64)/int64(time.Second) {
		return nil, fmt.Errorf("RSS 刷新间隔无效")
	}
	for _, raw := range c.Plugins.RSS.URLs {
		if _, err := rss.ParseURL(raw); err != nil {
			return nil, err
		}
	}
	if c.Plugins.Ntfy.Enabled {
		if _, err := c.Plugins.Ntfy.SubscriptionURL(); err != nil {
			return nil, err
		}
	}
	return time.LoadLocation(c.Plugins.Time.Timezone)
}
func saveConfig(path string, c Config) error {
	c.Resolution = c.Canvas()
	cols := c.Layout.columns()
	c.Layout = Layout{Left: cols[0], Right: cols[1]}
	data, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	return storage.Write(path, data)
}
func readForm(r *http.Request, c Config) (Config, error) {
	if r.PostForm.Has("layout") {
		layout := Layout{Left: r.PostForm["left"], Right: r.PostForm["right"]}
		if len(layout.Left)+len(layout.Right) == 0 {
			return c, fmt.Errorf("布局缺少栏目")
		}
		if err := layout.validate(); err != nil {
			return c, err
		}
		c.Layout = layout
		c.Plugins.Countdown.Enabled = r.FormValue("countdown") == "on"
		c.Plugins.RSS.Enabled = r.FormValue("rss") == "on"
		c.Plugins.Todoist.Enabled = r.FormValue("todoist") == "on"
		c.Plugins.YearProgress.Enabled = r.FormValue("year_progress") == "on"
		c.Plugins.Time.Enabled = r.FormValue("clock") == "on"
	}
	if r.PostForm.Has("page_width") || r.PostForm.Has("page_height") {
		width, widthErr := strconv.Atoi(r.PostForm.Get("page_width"))
		height, heightErr := strconv.Atoi(r.PostForm.Get("page_height"))
		if widthErr != nil || heightErr != nil || width < 1 || height < 1 {
			return c, fmt.Errorf("页面宽度和高度须为正整数")
		}
		c.Resolution = Resolution{Width: width, Height: height}
	}
	if r.PostForm.Has("orientation") {
		c.Orientation = r.FormValue("orientation")
	}
	c.Plugins.Time.Timezone = strings.TrimSpace(r.FormValue("timezone"))
	c.Plugins.Time.Format = r.FormValue("format")
	if r.Form.Has("week_start") {
		c.Plugins.Calendar.WeekStart = r.FormValue("week_start")
		c.Plugins.Calendar.Enabled = r.FormValue("calendar") == "on"
		c.Plugins.Calendar.HighlightToday = r.FormValue("highlight_today") == "on"
	}
	c.Plugins.Hitokoto.Enabled = r.FormValue("hitokoto") == "on"
	c.Plugins.Hitokoto.Category = r.FormValue("category")
	if r.PostForm.Has("weather_precipitation_present") {
		c.Plugins.Weather.Precipitation = r.PostForm.Get("weather_precipitation") == "on"
	}
	c.Plugins.Weather.City = strings.TrimSpace(r.FormValue("city"))
	c.Plugins.Weather.Enabled = r.FormValue("weather") == "on"
	if r.PostForm.Has("event_name") || r.PostForm.Has("event_date") {
		names, dates := r.PostForm["event_name"], r.PostForm["event_date"]
		if len(names) != len(dates) {
			return c, fmt.Errorf("事件名称与日期不匹配")
		}
		c.Plugins.Countdown.Events = nil
		for i, name := range names {
			name, date := strings.TrimSpace(name), strings.TrimSpace(dates[i])
			if name != "" || date != "" {
				c.Plugins.Countdown.Events = append(c.Plugins.Countdown.Events, countdown.Event{Name: name, Date: date})
			}
		}
	}
	if r.PostForm.Has("rss_urls") {
		c.Plugins.RSS.URLs = strings.Fields(r.PostForm.Get("rss_urls"))
		interval, err := strconv.Atoi(r.PostForm.Get("rss_refresh"))
		if err != nil || interval < 1 {
			return c, fmt.Errorf("RSS 刷新间隔须为正整数秒")
		}
		c.Plugins.RSS.Refresh = interval
	}
	if r.PostForm.Has("todoist_filter") {
		c.Plugins.Todoist.Filter = strings.TrimSpace(r.FormValue("todoist_filter"))
	}
	c.Plugins.Ntfy.Enabled = r.FormValue("ntfy") == "on"
	if r.PostForm.Has("topic_url") {
		names, urls := r.PostForm["topic_name"], r.PostForm["topic_url"]
		if len(names) != len(urls) {
			return c, fmt.Errorf("主题名称与地址不匹配")
		}
		c.Plugins.Ntfy.Topic = ""
		c.Plugins.Ntfy.Topics = nil
		c.Plugins.Ntfy.Channels = nil
		for i, address := range urls {
			name := strings.TrimSpace(names[i])
			address = strings.TrimSpace(address)
			if address == "" && name != "" {
				return c, fmt.Errorf("请为主题填写 URL")
			}
			c.Plugins.Ntfy.Channels = append(c.Plugins.Ntfy.Channels, ntfy.Topic{Name: name, URL: address})
		}
		c.Plugins.Ntfy.Channels = c.Plugins.Ntfy.NamedTopics()
	} else if r.PostForm.Has("topic") {
		c.Plugins.Ntfy.Topic = ""
		c.Plugins.Ntfy.Channels = nil
		c.Plugins.Ntfy.Topics = strings.Fields(r.FormValue("topic"))
	}
	for k, dst := range map[string]*int{"refresh": &c.Refresh, "weather_refresh": &c.Plugins.Weather.Refresh, "ntfy_refresh": &c.Plugins.Ntfy.Refresh} {
		v, err := strconv.Atoi(r.FormValue(k))
		if err != nil {
			return c, fmt.Errorf("请填写整数刷新间隔")
		}
		*dst = v
	}
	for k, dst := range map[string]*float64{"latitude": &c.Plugins.Weather.Latitude, "longitude": &c.Plugins.Weather.Longitude} {
		v, err := strconv.ParseFloat(r.FormValue(k), 64)
		if err != nil {
			return c, fmt.Errorf("请填写数字经纬度")
		}
		*dst = v
	}
	return c, nil
}
func (a *application) admin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	c := a.current().config
	if strings.TrimSpace(c.Admin.Password) == "" {
		http.Error(w, "请先在配置文件中设置 admin.password 并重启服务", http.StatusServiceUnavailable)
		return
	}
	username, password, ok := r.BasicAuth()
	supplied := sha256.Sum256([]byte(password))
	expected := sha256.Sum256([]byte(c.Admin.Password))
	if !ok || username != "admin" || subtle.ConstantTimeCompare(supplied[:], expected[:]) != 1 {
		w.Header().Set("WWW-Authenticate", `Basic realm="Dashboard", charset="UTF-8"`)
		http.Error(w, "请使用管理员账号登录", http.StatusUnauthorized)
		return
	}
	message := ""
	if r.Method == "POST" {
		r.Body = http.MaxBytesReader(w, r.Body, 16384)
		if err := r.ParseForm(); err != nil {
			var limit *http.MaxBytesError
			if errors.As(err, &limit) {
				http.Error(w, "配置表单超过大小限制", http.StatusRequestEntityTooLarge)
			} else {
				http.Error(w, "无法读取配置表单，请重新打开后台后再提交", http.StatusBadRequest)
			}
			return
		}
		if r.PostForm.Get("csrf") != a.csrf {
			w.WriteHeader(http.StatusForbidden)
			a.renderAdmin(w, c, "此表单已失效，已载入当前配置。请重新填写要修改的项目后保存。")
			return
		}
		var err error
		c, err = readForm(r, c)
		var loc *time.Location
		if err == nil {
			loc, err = validate(c)
		}
		if err == nil {
			a.mu.Lock()
			previous := a.state.config.Plugins.Countdown.Events
			if !r.PostForm.Has("event_name") && !r.PostForm.Has("event_date") {
				c.Plugins.Countdown.Events = previous
			}
			changed := !slices.Equal(previous, c.Plugins.Countdown.Events)
			if changed {
				dir := c.storageDir(a.path)
				err = os.MkdirAll(dir, 0700)
				if err == nil {
					err = countdown.SaveEvents(filepath.Join(dir, "countdown-events.json"), c.Plugins.Countdown.Events)
				}
			}
			if err == nil {
				err = saveConfig(a.path, c)
				if err != nil && changed {
					err = errors.Join(err, countdown.SaveEvents(filepath.Join(c.storageDir(a.path), "countdown-events.json"), previous))
				}
			}
			if err == nil {
				a.activate(c, loc)
			}
			a.mu.Unlock()
			if err == nil {
				http.Redirect(w, r, "/admin?saved=1", http.StatusSeeOther)
				return
			}
		}
		message = err.Error()
		w.WriteHeader(400)
	} else if r.Method != "GET" {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "请求方法无效", 405)
		return
	} else if r.URL.Query().Get("saved") == "1" {
		message = "配置已保存，将在下一次页面刷新时显示。"
	}
	a.renderAdmin(w, c, message)
}

func (a *application) renderAdmin(w http.ResponseWriter, c Config, message string) {
	if err := adminPage.Execute(w, map[string]any{"Columns": c.columns(), "C": c, "CSRF": a.csrf, "Message": message}); err != nil {
		log.Print(err)
	}
}
