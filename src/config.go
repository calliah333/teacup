package main

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Username           string
	Password           string
	APIKey             string // accepted in the x-api-key header; empty disables it
	Port               string
	MaxFileSize        int64 // bytes per file
	MaxFilesPerRequest int
	DefaultTTL         time.Duration
	MaxTTL             time.Duration // 0 means no maximum
	AllowPermanent     bool
	HashLength         int    // characters in generated file IDs
	MaxStorage         int64  // bytes across all files; 0 means no cap
	WebhookURL         string // receives file.viewed events; empty disables them
	WebhookSecret      string // signs webhook bodies; empty leaves them unsigned
}

func defaultConfig() Config {
	return Config{
		Port:               ":8080",
		MaxFileSize:        100 << 20,
		MaxFilesPerRequest: 20,
		DefaultTTL:         3 * time.Hour,
		AllowPermanent:     true,
		HashLength:         defaultHashLength,
	}
}

var configEnvKeys = []string{
	"USERNAME",
	"PASSWORD",
	"API_KEY",
	"PORT",
	"MAX_FILE_SIZE_MB",
	"MAX_FILES_PER_REQUEST",
	"MAX_STORAGE_MB",
	"DEFAULT_TTL_HOURS",
	"MAX_TTL_HOURS",
	"ALLOW_PERMANENT",
	"HASH_LENGTH",
	"WEBHOOK_URL",
	"WEBHOOK_SECRET",
}

func applyConfigSetting(cfg *Config, key, value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	var parseErr error
	switch strings.ToLower(key) {
	case "username":
		cfg.Username = value
	case "password":
		cfg.Password = value
	case "api_key":
		cfg.APIKey = value
	case "port":
		cfg.Port = value
	case "max_file_size_mb":
		var mb int
		mb, parseErr = parsePositiveInt(value, 1<<20) // up to 1 TB
		cfg.MaxFileSize = int64(mb) << 20
	case "max_files_per_request":
		cfg.MaxFilesPerRequest, parseErr = parsePositiveInt(value, 10000)
	case "max_storage_mb":
		var mb int
		mb, parseErr = parsePositiveInt(value, 1<<30) // up to 1 PB
		cfg.MaxStorage = int64(mb) << 20
	case "default_ttl_hours":
		cfg.DefaultTTL, parseErr = parseHours(value)
	case "max_ttl_hours":
		cfg.MaxTTL, parseErr = parseHours(value)
	case "allow_permanent":
		cfg.AllowPermanent, parseErr = strconv.ParseBool(value)
	case "webhook_url":
		// The URL may hold credentials, so errors never quote it.
		if err := validateWebhookURL(value); err != nil {
			return fmt.Errorf("invalid WEBHOOK_URL: %w", err)
		}
		cfg.WebhookURL = value
	case "webhook_secret":
		cfg.WebhookSecret = value
	case "hash_length":
		cfg.HashLength, parseErr = parsePositiveInt(value, maxHashLength)
		if parseErr == nil && cfg.HashLength < minHashLength {
			parseErr = fmt.Errorf("out of range")
		}
	}
	if parseErr != nil {
		return fmt.Errorf("invalid value %q for %s", value, key)
	}
	return nil
}

func loadConfig(configPath string) (Config, error) {
	cfg := defaultConfig()

	file, err := os.Open(configPath)
	if err != nil && !os.IsNotExist(err) {
		return Config{}, fmt.Errorf("failed to open config file: %w", err)
	}
	if err == nil {
		defer file.Close()

		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			// Skip empty lines and comments
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}

			// Parse key=value format
			parts := strings.SplitN(line, "=", 2)
			if len(parts) != 2 {
				continue
			}

			key := strings.TrimSpace(parts[0])
			value := strings.TrimSpace(parts[1])
			if err := applyConfigSetting(&cfg, key, value); err != nil {
				return Config{}, err
			}
		}

		if err := scanner.Err(); err != nil {
			return Config{}, fmt.Errorf("error reading config file: %w", err)
		}
	}

	// Environment variables override values from the config file (and allow
	// running without a .env file at all).
	for _, key := range configEnvKeys {
		if value, ok := os.LookupEnv(key); ok {
			if err := applyConfigSetting(&cfg, key, value); err != nil {
				return Config{}, err
			}
		}
	}

	if cfg.Username == "" {
		return Config{}, fmt.Errorf("username not configured (set USERNAME in %s or environment)", configPath)
	}

	if cfg.Password == "" {
		return Config{}, fmt.Errorf("password not configured (set PASSWORD in %s or environment)", configPath)
	}

	if cfg.MaxTTL > 0 && cfg.DefaultTTL > cfg.MaxTTL {
		return Config{}, fmt.Errorf("DEFAULT_TTL_HOURS exceeds MAX_TTL_HOURS")
	}

	// Normalize port format (ensure it starts with ":")
	if !strings.HasPrefix(cfg.Port, ":") {
		cfg.Port = ":" + cfg.Port
	}

	return cfg, nil
}

func parsePositiveInt(value string, max int) (int, error) {
	n, err := strconv.Atoi(value)
	if err != nil || n <= 0 || n > max {
		return 0, fmt.Errorf("out of range")
	}
	return n, nil
}

func parseHours(value string) (time.Duration, error) {
	hours, err := strconv.ParseFloat(value, 64)
	// The upper bound (about 114 years) keeps the duration from overflowing.
	if err != nil || !(hours > 0 && hours <= 1e6) {
		return 0, fmt.Errorf("out of range")
	}
	return time.Duration(hours * float64(time.Hour)), nil
}
