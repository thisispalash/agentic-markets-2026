package cli

import (
	"bufio"
	"os"
	"strings"
)

// loadEnv reads the nearest .env without overriding variables already set.
// It walks from the working directory toward the root, at most four levels.
func loadEnv() {
	dir, err := os.Getwd()
	if err != nil {
		return
	}
	for i := 0; i < 4; i++ {
		path := dir + string(os.PathSeparator) + ".env"
		if loadEnvFile(path) {
			return
		}
		parent := strings.TrimRight(dir, string(os.PathSeparator))
		idx := strings.LastIndex(parent, string(os.PathSeparator))
		if idx <= 0 {
			return
		}
		dir = parent[:idx]
	}
}

func loadEnvFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.Trim(strings.TrimSpace(val), `"'`)
		if key == "" || os.Getenv(key) != "" {
			continue
		}
		_ = os.Setenv(key, val)
	}
	return true
}
