// Package home finds the folder that holds the person's configuration.
package home

import "os"

// Dir is the home folder, or TENTACLES_HOME when it is set. Tests set it, so
// that no test reads or changes the real configuration.
func Dir() (string, error) {
	if d := os.Getenv("TENTACLES_HOME"); d != "" {
		return d, nil
	}
	return os.UserHomeDir()
}
