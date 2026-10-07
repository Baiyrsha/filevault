package config

import (
	"os"
	"strconv"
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
