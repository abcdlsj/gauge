//go:build debug

package updater

import (
	"os"
	"strings"
)

func readTestEnv(key string) string {
	return strings.TrimSpace(os.Getenv(key))
}
