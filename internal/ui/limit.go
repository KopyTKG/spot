package ui

import "gitlab.com/KopyTKG/spot/internal/config"

// readSmall is config.ReadSmall: what a config names as a stylesheet or an
// image is read by the daemon.
func readSmall(path string, limit int64) ([]byte, error) { return config.ReadSmall(path, limit) }
