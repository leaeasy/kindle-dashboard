package countdown

import (
	"elinkdashboard/internal/storage"
	"encoding/json"
	"fmt"
	"os"
)

func (c *Config) LoadEvents(path string) error {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, &c.Events); err != nil {
		return fmt.Errorf("读取倒计时事件: %w", err)
	}
	return nil
}

func SaveEvents(path string, events []Event) error {
	if events == nil {
		events = []Event{}
	}
	data, err := json.MarshalIndent(events, "", "  ")
	if err != nil {
		return err
	}
	return storage.Write(path, data)
}
