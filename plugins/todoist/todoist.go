package todoist

import (
	"elinkdashboard/internal/httpfetch"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"
)

type Config struct {
	APIToken string `yaml:"api_token"`
	Enabled  bool
	Filter   string
}

type Task struct {
	Content string
	Due     *struct{ Date string }
}

func (c Config) Token() string {
	if token := strings.TrimSpace(c.APIToken); token != "" {
		return token
	}
	return strings.TrimSpace(os.Getenv("TODOIST_API_TOKEN"))
}

func (c Config) Fetch() ([]Task, error) {
	token := c.Token()
	if token == "" {
		return nil, fmt.Errorf("缺少 plugins.todoist.api_token")
	}
	q := url.Values{"limit": {"5"}}
	endpoint := "https://api.todoist.com/api/v1/tasks"
	if c.Filter != "" {
		endpoint += "/filter"
		q.Set("query", c.Filter)
		q.Set("lang", "en")
	}
	body, err := httpfetch.Get(endpoint+"?"+q.Encode(), token)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	var page struct{ Results []Task }
	if err := json.NewDecoder(body).Decode(&page); err != nil {
		return nil, err
	}
	return page.Results, nil
}
