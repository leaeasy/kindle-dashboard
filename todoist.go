package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"
)

type Task struct {
	Content string
	Due     *struct{ Date string }
}

func (c Config) todoistToken() string {
	if token := strings.TrimSpace(c.Todoist.APIToken); token != "" {
		return token
	}
	return strings.TrimSpace(os.Getenv("TODOIST_API_TOKEN"))
}

func (c Config) tasks() ([]Task, error) {
	token := c.todoistToken()
	if token == "" {
		return nil, fmt.Errorf("缺少 todoist.api_token")
	}
	q := url.Values{"limit": {"5"}}
	endpoint := "https://api.todoist.com/api/v1/tasks"
	if c.Todoist.Filter != "" {
		endpoint += "/filter"
		q.Set("query", c.Todoist.Filter)
		q.Set("lang", "en")
	}
	body, err := request(endpoint+"?"+q.Encode(), token)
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
