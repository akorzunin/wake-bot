package main

import (
	"bufio"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // Keep IANA time zones available in the scratch image.
	"unicode"
)

type config struct {
	token, dbPath string
	proxy         *url.URL
	allowed       map[int64]bool
	zone          *time.Location
}

func readConfig(path string) (config, error) {
	values, err := readEnvFile(path)
	if err != nil {
		return config{}, err
	}
	get := func(key string) string {
		if value, ok := os.LookupEnv(key); ok {
			return strings.TrimSpace(value)
		}
		return values[key]
	}
	cfg := config{token: get("TG_TOKEN"), dbPath: get("WAKE_DB_PATH"), allowed: map[int64]bool{}}
	if cfg.token == "" {
		return config{}, fmt.Errorf("TG_TOKEN is required")
	}
	if raw := get("TG_PROXY"); raw != "" {
		cfg.proxy, err = url.Parse(raw)
		if err != nil || cfg.proxy.Hostname() == "" || cfg.proxy.Path != "" || cfg.proxy.RawQuery != "" || cfg.proxy.Fragment != "" {
			return config{}, fmt.Errorf("TG_PROXY must be a proxy URL such as http://127.0.0.1:12334")
		}
		switch cfg.proxy.Scheme {
		case "http", "https", "socks5", "socks5h":
		default:
			return config{}, fmt.Errorf("TG_PROXY requires an http, https, socks5, or socks5h URL")
		}
	}
	for _, user := range strings.FieldsFunc(get("ALLOWED_USERS"), func(r rune) bool {
		return r == ',' || unicode.IsSpace(r)
	}) {
		id, err := strconv.ParseInt(user, 10, 64)
		if err != nil || id <= 0 {
			return config{}, fmt.Errorf("ALLOWED_USERS must contain positive numeric Telegram user IDs")
		}
		cfg.allowed[id] = true
	}
	if len(cfg.allowed) == 0 {
		return config{}, fmt.Errorf("ALLOWED_USERS is required")
	}
	zone := get("TIME_ZONE")
	if zone == "" {
		zone = "UTC"
	}
	cfg.zone, err = time.LoadLocation(zone)
	if err != nil {
		return config{}, fmt.Errorf("invalid TIME_ZONE: %w", err)
	}
	if cfg.dbPath == "" {
		cfg.dbPath = "data/wake-bot.db"
	}
	return cfg, nil
}

func readEnvFile(path string) (map[string]string, error) {
	values := map[string]string{}
	file, err := os.Open(path)
	if os.IsNotExist(err) {
		return values, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for line := 1; scanner.Scan(); line++ {
		text := strings.TrimSpace(scanner.Text())
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		key, value, ok := strings.Cut(text, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" || strings.ContainsFunc(key, unicode.IsSpace) {
			return nil, fmt.Errorf("%s:%d: expected KEY=VALUE", path, line)
		}
		values[key] = strings.TrimSpace(value)
	}
	return values, scanner.Err()
}
