package config

import (
	"os"
	"strconv"
	"time"
)

// Get returns the value of the environment variable key, or def when unset.
func Get(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

// GetInt returns the integer value of the environment variable key, or def
// when unset or unparsable.
func GetInt(key string, def int) int {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

// GetDuration parses the environment variable key as a Go duration
// (e.g. "30s", "1h"), or returns def when unset or unparsable.
func GetDuration(key string, def time.Duration) time.Duration {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return def
}

// GetBool returns the boolean value of the environment variable key, or def
// when unset or unparsable.
func GetBool(key string, def bool) bool {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
	}
	return def
}
