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
	"strconv"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

//go:embed admin.html
var adminHTML string
var adminPage = template.Must(template.New("settings").Parse(adminHTML))

type snapshot struct {
	config  Config
	loc     *time.Location
	weather feed[Weather]
	notes   feed[[]Notice]
	tasks   feed[[]Task]
	rss     feed[rssResult]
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
	if c.RSS.Enabled {
		s.rss.status = "正在更新"
		path := filepath.Join(filepath.Dir(a.path), "rss-cache.json")
		cache := loadRSSCache(path)
		s.rss.value.Entries = c.RSS.cachedEntries(cache)
		firstPoll := true
		go s.rss.poll(s.done, c.RSS.Interval(), func() (rssResult, error) {
			a.rssMu.Lock()
			defer a.rssMu.Unlock()
			select {
			case <-s.done:
				return rssResult{}, nil
			default:
			}
			if firstPoll {
				cache = loadRSSCache(path)
				firstPoll = false
			}
			result, updated := c.rssEntries(cache)
			select {
			case <-s.done:
				return result, nil
			default:
			}
			if updated {
				if err := saveRSSCache(path, cache); err != nil {
					log.Printf("RSS: 无法保存缓存: %v", err)
				}
			}
			return result, nil
		})
	}
	if c.Todoist.Enabled {
		if c.todoistToken() == "" {
			s.tasks.status = "请在配置文件中设置 todoist.api_token"
		} else {
			s.tasks.status = "正在更新"
			go s.tasks.poll(s.done, c.Refresh, c.tasks)
		}
	}
	if c.Weather.Enabled {
		go s.weather.poll(s.done, c.Weather.Refresh, c.weather)
	}
	if c.Ntfy.Enabled {
		go s.notes.poll(s.done, c.Ntfy.Refresh, c.notices)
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
	if err := c.Countdown.validate(); err != nil {
		return nil, err
	}
	if err := c.Layout.validate(); err != nil {
		return nil, err
	}
	for _, v := range []int{c.Refresh, c.Weather.Refresh, c.Ntfy.Refresh} {
		if v < 1 || int64(v) > int64(math.MaxInt64)/int64(time.Second) {
			return nil, fmt.Errorf("各项刷新间隔须为有效的正整数秒")
		}
	}
	if c.Listen == "" || c.Time.Format == "" || c.Time.Timezone == "" {
		return nil, fmt.Errorf("请填写监听地址、时间格式和时区")
	}
	if c.Weather.Enabled && (strings.TrimSpace(c.Weather.City) == "" || math.IsNaN(c.Weather.Latitude) || math.IsNaN(c.Weather.Longitude) || math.Abs(c.Weather.Latitude) > 90 || math.Abs(c.Weather.Longitude) > 180) {
		return nil, fmt.Errorf("请检查城市名称及经纬度")
	}
	if c.Calendar.WeekStart != "monday" && c.Calendar.WeekStart != "sunday" {
		return nil, fmt.Errorf("每周起始日请选择周一或周日")
	}
	if v := c.Hitokoto.Category; v != "" && v != "d" && v != "i" {
		return nil, fmt.Errorf("请选择有效的一言类别")
	}
	if c.RSS.Enabled && len(c.RSS.URLs) == 0 {
		return nil, fmt.Errorf("请填写至少一个 RSS 订阅地址")
	}
	if c.RSS.Refresh < 0 || int64(c.RSS.Refresh) > int64(math.MaxInt64)/int64(time.Second) {
		return nil, fmt.Errorf("RSS 刷新间隔无效")
	}
	for _, raw := range c.RSS.URLs {
		if _, err := feedURL(raw); err != nil {
			return nil, err
		}
	}
	if c.Ntfy.Enabled {
		if _, err := c.subscriptionURL(); err != nil {
			return nil, err
		}
	}
	return time.LoadLocation(c.Time.Timezone)
}
func saveConfig(path string, c Config) error {
	c.Resolution = c.Canvas()
	cols := c.Layout.columns()
	c.Layout = Layout{Left: cols[0], Right: cols[1]}
	data, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".dashboard-*.yaml")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	cerr := f.Close()
	if err != nil {
		return err
	}
	if cerr != nil {
		return cerr
	}
	return os.Rename(f.Name(), path)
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
		c.Countdown.Enabled = r.FormValue("countdown") == "on"
		c.RSS.Enabled = r.FormValue("rss") == "on"
		c.Todoist.Enabled = r.FormValue("todoist") == "on"
		c.YearProgress.Enabled = r.FormValue("year_progress") == "on"
		c.Time.Enabled = r.FormValue("clock") == "on"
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
	c.Time.Timezone = strings.TrimSpace(r.FormValue("timezone"))
	c.Time.Format = r.FormValue("format")
	if r.Form.Has("week_start") {
		c.Calendar.WeekStart = r.FormValue("week_start")
		c.Calendar.Enabled = r.FormValue("calendar") == "on"
		c.Calendar.HighlightToday = r.FormValue("highlight_today") == "on"
	}
	c.Hitokoto.Enabled = r.FormValue("hitokoto") == "on"
	c.Hitokoto.Category = r.FormValue("category")
	c.Weather.City = strings.TrimSpace(r.FormValue("city"))
	c.Weather.Enabled = r.FormValue("weather") == "on"
	if r.PostForm.Has("event_name") || r.PostForm.Has("event_date") {
		names, dates := r.PostForm["event_name"], r.PostForm["event_date"]
		if len(names) != len(dates) {
			return c, fmt.Errorf("事件名称与日期不匹配")
		}
		c.Countdown.Events = nil
		for i, name := range names {
			name, date := strings.TrimSpace(name), strings.TrimSpace(dates[i])
			if name != "" || date != "" {
				c.Countdown.Events = append(c.Countdown.Events, CountdownEvent{Name: name, Date: date})
			}
		}
	}
	if r.PostForm.Has("rss_urls") {
		c.RSS.URLs = strings.Fields(r.PostForm.Get("rss_urls"))
		interval, err := strconv.Atoi(r.PostForm.Get("rss_refresh"))
		if err != nil || interval < 1 {
			return c, fmt.Errorf("RSS 刷新间隔须为正整数秒")
		}
		c.RSS.Refresh = interval
	}
	if r.PostForm.Has("todoist_filter") {
		c.Todoist.Filter = strings.TrimSpace(r.FormValue("todoist_filter"))
	}
	c.Ntfy.Enabled = r.FormValue("ntfy") == "on"
	if r.PostForm.Has("topic_url") {
		names, urls := r.PostForm["topic_name"], r.PostForm["topic_url"]
		if len(names) != len(urls) {
			return c, fmt.Errorf("主题名称与地址不匹配")
		}
		c.Ntfy.Topic = ""
		c.Ntfy.Topics = nil
		c.Ntfy.Channels = nil
		for i, address := range urls {
			name := strings.TrimSpace(names[i])
			address = strings.TrimSpace(address)
			if address == "" && name != "" {
				return c, fmt.Errorf("请为主题填写 URL")
			}
			c.Ntfy.Channels = append(c.Ntfy.Channels, NtfyTopic{Name: name, URL: address})
		}
		c.Ntfy.Channels = c.NamedTopics()
	} else if r.PostForm.Has("topic") {
		c.Ntfy.Topic = ""
		c.Ntfy.Channels = nil
		c.Ntfy.Topics = strings.Fields(r.FormValue("topic"))
	}
	for k, dst := range map[string]*int{"refresh": &c.Refresh, "weather_refresh": &c.Weather.Refresh, "ntfy_refresh": &c.Ntfy.Refresh} {
		v, err := strconv.Atoi(r.FormValue(k))
		if err != nil {
			return c, fmt.Errorf("请填写整数刷新间隔")
		}
		*dst = v
	}
	for k, dst := range map[string]*float64{"latitude": &c.Weather.Latitude, "longitude": &c.Weather.Longitude} {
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
			err = saveConfig(a.path, c)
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
