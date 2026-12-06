package hitokoto

import (
	"context"
	"elinkdashboard/internal/httpfetch"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"time"
)

type Config struct {
	Enabled  bool
	Category string
}
type Quote struct {
	Text   string `json:"hitokoto"`
	Source string `json:"from"`
	Author string `json:"from_who"`
}

func (c Config) Fetch(ctx context.Context) Quote {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	query := url.Values{"max_length": {"32"}}
	if c.Category != "" {
		query.Set("c", c.Category)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://v1.hitokoto.cn/?"+query.Encode(), nil)
	if err != nil {
		return Quote{}
	}
	resp, err := httpfetch.Client.Do(req)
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
