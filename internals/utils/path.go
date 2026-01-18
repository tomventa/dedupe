package utils

import (
	"os"
	"strings"
)

func NormalizePath(path string) string {
	output := strings.TrimSpace(path)
	// ~ -> home directory
	if strings.HasPrefix(output, "~") {
		homeDir, err := os.UserHomeDir()
		if err == nil {
			output = strings.Replace(output, "~", homeDir, 1)
		}
	}
	output = strings.ReplaceAll(output, "//", "/")
	return output
}
