package main

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type RSSConfig struct {
	Enabled bool
	URLs    []string
	Refresh int `yaml:"refresh_seconds"`
}

type feedEntry struct {
	Title, Source, URL string
	Published          time.Time
}

type syndicationItem struct {
	Title string `xml:"title"`
	Links []struct {
		Text string `xml:",chardata"`
		Href string `xml:"href,attr"`
		Rel  string `xml:"rel,attr"`
	} `xml:"link"`
	PubDate   string `xml:"pubDate"`
	Published string `xml:"published"`
	Updated   string `xml:"updated"`
}

func feedURL(value string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(value))
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return nil, fmt.Errorf("RSS 订阅地址须为完整的 HTTP 或 HTTPS URL")
	}
	return u, nil
}

func readSyndication(body io.Reader, base *url.URL) ([]feedEntry, error) {
	var doc struct {
		XMLName xml.Name
		Channel struct {
			Title string            `xml:"title"`
			Items []syndicationItem `xml:"item"`
		} `xml:"channel"`
		Title   string            `xml:"title"`
		Entries []syndicationItem `xml:"entry"`
	}
	if err := xml.NewDecoder(io.LimitReader(body, 4<<20)).Decode(&doc); err != nil {
		return nil, err
	}
	var items []syndicationItem
	var source string
	switch doc.XMLName.Local {
	case "rss":
		items, source = doc.Channel.Items, doc.Channel.Title
	case "feed":
		items, source = doc.Entries, doc.Title
	default:
		return nil, fmt.Errorf("响应根元素为 <%s>，预期 RSS 或 Atom", doc.XMLName.Local)
	}
	source = strings.TrimSpace(source)
	if source == "" {
		source = base.Hostname()
	}
	var entries []feedEntry
	for _, item := range items {
		title := strings.TrimSpace(item.Title)
		if title == "" {
			continue
		}
		entry := feedEntry{Title: title, Source: source}
		for _, link := range item.Links {
			if link.Rel != "" && link.Rel != "alternate" {
				continue
			}
			raw := strings.TrimSpace(link.Href)
			if raw == "" {
				raw = strings.TrimSpace(link.Text)
			}
			if raw == "" {
				continue
			}
			if u, err := base.Parse(raw); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.User == nil {
				entry.URL = u.String()
				break
			}
		}
		entry.Published, _ = mail.ParseDate(strings.TrimSpace(item.PubDate))
		if entry.Published.IsZero() {
			entry.Published, _ = time.Parse(time.RFC3339, strings.TrimSpace(item.Published))
		}
		if entry.Published.IsZero() {
			entry.Published, _ = time.Parse(time.RFC3339, strings.TrimSpace(item.Updated))
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

type rssResult struct {
	Entries []feedEntry
	Failed  int
}

type rssCache map[string][]feedEntry

func loadRSSCache(path string) rssCache {
	cache := make(rssCache)
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return cache
	}
	if err == nil {
		err = json.Unmarshal(data, &cache)
	}
	if err != nil {
		log.Printf("RSS: 无法读取缓存: %v", err)
		return make(rssCache)
	}
	if cache == nil {
		cache = make(rssCache)
	}
	return cache
}

func saveRSSCache(path string, cache rssCache) error {
	data, err := json.Marshal(cache)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".rss-cache-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func (r RSSConfig) sources() []*url.URL {
	var sources []*url.URL
	seen := map[string]bool{}
	for _, raw := range r.URLs {
		u, err := feedURL(raw)
		if err == nil && !seen[u.String()] {
			seen[u.String()] = true
			sources = append(sources, u)
		}
	}
	return sources
}

func rssLatest(entries []feedEntry) []feedEntry {
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].Published.After(entries[j].Published) })
	if len(entries) > 5 {
		return entries[:5]
	}
	return entries
}

func (r RSSConfig) cachedEntries(cache rssCache) []feedEntry {
	var entries []feedEntry
	for _, u := range r.sources() {
		entries = append(entries, cache[u.String()]...)
	}
	return rssLatest(entries)
}

func fetchRSS(u *url.URL) ([]feedEntry, error) {
	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64; rv:128.0) Gecko/20100101 Firefox/128.0")
	req.Header.Set("Accept", "application/rss+xml, application/atom+xml, application/xml;q=0.9, text/xml;q=0.9, */*;q=0.1")
	body, err := requestBody(req)
	if err != nil {
		var dnsErr *net.DNSError
		var netErr net.Error
		var requestErr *url.Error
		reason := "网络或 TLS 连接失败"
		switch {
		case errors.As(err, &dnsErr):
			reason = "DNS 解析失败"
		case errors.As(err, &netErr) && netErr.Timeout():
			reason = "请求超时"
		case !errors.As(err, &requestErr):
			reason = err.Error()
		}
		log.Printf("RSS %s: %s", u.Hostname(), reason)
		return nil, err
	}
	entries, err := readSyndication(body, u)
	body.Close()
	if err != nil {
		log.Printf("RSS %s: 解析订阅失败: %v", u.Hostname(), err)
		return nil, err
	}
	return rssLatest(entries), nil
}

func (c Config) rssEntries(cache rssCache) (rssResult, bool) {
	var result rssResult
	updated := false
	for _, u := range c.RSS.sources() {
		entries, err := fetchRSS(u)
		if err != nil {
			result.Failed++
			continue
		}
		cache[u.String()] = entries
		updated = true
	}
	result.Entries = c.RSS.cachedEntries(cache)
	return result, updated
}

func (r RSSConfig) Interval() int {
	if r.Refresh == 0 {
		return 900
	}
	return r.Refresh
}
