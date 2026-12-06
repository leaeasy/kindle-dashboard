package httpfetch

import (
	"fmt"
	"io"
	"net/http"
	"time"
)

var Client = http.Client{Timeout: 10 * time.Second}

func Get(address, token string) (io.ReadCloser, error) {
	req, err := http.NewRequest("GET", address, nil)
	if err != nil {
		return nil, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return Body(req)
}

func Body(req *http.Request) (io.ReadCloser, error) {
	resp, err := Client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return resp.Body, nil
}
