package config

import (
	"fmt"
	"io"
	"os"
	"syscall"
)

const maxConfig = 4 << 20

// ReadFile reads a config file, up to a size no real config comes near. A pipe
// is allowed (`spot <(generate)`), so the limit is on what is read.
func ReadFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxConfig+1))
	if err == nil && len(b) > maxConfig {
		err = fmt.Errorf("%s: larger than %d bytes", path, maxConfig)
	}
	return b, err
}

// readRegular is ReadFile for a file that must be an ordinary one, such as an
// included one: a pipe there would hold the daemon.
func readRegular(path string) ([]byte, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	return ReadFile(path)
}

// ReadSmall reads a regular file of at most limit bytes. What a config names as
// a stylesheet or an image is read by the daemon: a device or a huge file there
// would take the daemon down.
func ReadSmall(path string, limit int64) ([]byte, error) {
	// Non-blocking, and checked on the open file: a path swapped for a pipe must
	// not stop the daemon.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: not a plain file", path)
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err == nil && int64(len(b)) > limit {
		err = fmt.Errorf("%s: larger than %d bytes", path, limit)
	}
	return b, err
}
