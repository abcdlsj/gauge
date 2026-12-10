//go:build !debug

package updater

import (
	"os"
	"strings"
	"testing"
)

func readTestEnv(key string) string {
	if !testing.Testing() {
		return ""
	}
	return strings.TrimSpace(os.Getenv(key))
}
