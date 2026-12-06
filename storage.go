package main

import (
	"os"
	"path/filepath"
)

func (c Config) storageDir(configPath string) string {
	dir := c.DataDir
	if dir == "" {
		dir = "data"
	}
	if filepath.IsAbs(dir) {
		return dir
	}
	return filepath.Join(filepath.Dir(configPath), dir)
}

func (c *Config) loadStorage(configPath string) error {
	dir := c.storageDir(configPath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	return c.Plugins.Countdown.LoadEvents(filepath.Join(dir, "countdown-events.json"))
}
