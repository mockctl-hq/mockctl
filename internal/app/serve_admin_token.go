package app

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// resolveServeAdminToken resolves the effective serve admin token in the
// EDL-058 precedence order: explicit option (flag/env, already applied to
// opts by the CLI edge) > ~/.mockctl/admin.token file. When the file does
// not exist yet it is generated (0600), mirroring daemon bootstrap in
// app.go, so loopback mutating admin calls always have a usable token.
// The resolved value is written back into opts.
func resolveServeAdminToken(opts *ServeOptions) string {
	if opts.AdminToken != "" {
		return opts.AdminToken
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	dir := filepath.Join(home, ".mockctl")
	file := filepath.Join(dir, "admin.token")

	data, readErr := os.ReadFile(file)
	if readErr == nil {
		if tok := strings.TrimSpace(string(data)); tok != "" {
			opts.AdminToken = tok
			return tok
		}
		readErr = fs.ErrNotExist // empty file: treat as missing, regenerate below by replacing
	} else if !errors.Is(readErr, fs.ErrNotExist) {
		return "" // unreadable for another reason: fail closed, never overwrite
	}

	if err := os.MkdirAll(dir, 0750); err != nil {
		return ""
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return ""
	}
	tok := hex.EncodeToString(raw)
	f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		// Lost a race with another process, or an empty file exists:
		// re-read whatever is there now.
		if again, rerr := os.ReadFile(file); rerr == nil {
			if existing := strings.TrimSpace(string(again)); existing != "" {
				opts.AdminToken = existing
				return existing
			}
		}
		return ""
	}
	defer func() { _ = f.Close() }()
	if _, err := f.WriteString(tok); err != nil {
		return ""
	}
	opts.AdminToken = tok
	return tok
}
