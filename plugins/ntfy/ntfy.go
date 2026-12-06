package ntfy

import (
	"elinkdashboard/internal/httpfetch"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"sort"
	"strings"
)

type Config struct {
	Enabled  bool
	Topic    string   `yaml:"topic_url,omitempty"`
	Topics   []string `yaml:"topic_urls,omitempty"`
	Channels []Topic  `yaml:"topics,omitempty"`
	TokenEnv string   `yaml:"token_env"`
	Refresh  int      `yaml:"refresh_seconds"`
}
type Topic struct {
	Name string `yaml:"name,omitempty"`
	URL  string `yaml:"url"`
}

type Notice struct {
	Event, Title, Message, Topic string
	DisplayName                  string `json:"-"`
	Time                         int64
}
type NoticeGroup struct {
	Name     string
	Messages []Notice
}

func GroupNotices(notes []Notice) []NoticeGroup {
	var groups []NoticeGroup
	for i, n := range notes {
		if i == 0 || n.Topic != notes[i-1].Topic {
			name := n.DisplayName
			if name == "" {
				name = n.Topic
			}
			groups = append(groups, NoticeGroup{Name: name})
		}
		group := &groups[len(groups)-1]
		group.Messages = append(group.Messages, n)
	}
	return groups
}

// NamedTopics merges older URL-only settings with named entries.
func (c Config) NamedTopics() []Topic {
	var topics []Topic
	indices := make(map[string]int)
	var entries []Topic
	for _, raw := range append([]string{c.Topic}, c.Topics...) {
		entries = append(entries, Topic{URL: raw})
	}
	for _, topic := range append(entries, c.Channels...) {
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
func (c Config) SubscriptionURL() (string, error) {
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

func (c Config) Fetch() ([]Notice, error) {
	address, err := c.SubscriptionURL()
	if err != nil {
		return nil, err
	}
	body, err := httpfetch.Get(address, os.Getenv(c.TokenEnv))
	if err != nil {
		return nil, err
	}
	defer body.Close()
	labels := map[string]string{}
	for _, topic := range c.NamedTopics() {
		if topic.Name != "" {
			u, _ := url.Parse(topic.URL) // validated by SubscriptionURL above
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
