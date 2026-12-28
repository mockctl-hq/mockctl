package shared

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

var xmlReplacer = strings.NewReplacer(
	"&", "&amp;",
	"<", "&lt;",
	">", "&gt;",
	"\"", "&quot;",
	"'", "&#39;",
)

// SanitizeANSI strips ANSI escape sequences, OSC sequences, and ASCII control characters
// (except tab/space) to prevent terminal spoofing and clipboard hijacking.
func SanitizeANSI(raw string) string {
	stripped := ansi.Strip(raw)
	return strings.Map(func(r rune) rune {
		if r == '\t' || r >= 0x20 && r != 0x7f {
			return r
		}
		return -1
	}, stripped)
}

// HasCRLF returns true if s contains carriage return, newline, or NUL bytes.
func HasCRLF(s string) bool {
	return strings.ContainsAny(s, "\r\n\x00")
}

// StripCRLF removes CR, LF, and NUL bytes to neutralize HTTP header splitting (CWE-113).
func StripCRLF(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == 0 {
			return -1
		}
		return r
	}, s)
}

// SanitizeXMLText escapes XML reserved characters to neutralize XML/entity injection.
func SanitizeXMLText(s string) string {
	return xmlReplacer.Replace(s)
}

// WriteFileAtomic writes data via a same-directory temp file + rename so readers never see partial files.
func WriteFileAtomic(targetPath string, data []byte, perm os.FileMode) error {
	cleanPath := filepath.Clean(targetPath)
	dir := filepath.Dir(cleanPath)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0750); err != nil {
			return err
		}
	}
	tmp, err := os.CreateTemp(dir, ".mockctl-atomic-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	success := false
	defer func() {
		if !success {
			_ = os.Remove(tmpName)
		}
	}()

	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, cleanPath); err != nil {
		return err
	}
	success = true
	return nil
}

// ResolveContainedPath resolves inputPath safely within baseDir, defending against traversal and symlink escape.
func ResolveContainedPath(baseDir, inputPath string) (string, error) {
	if HasCRLF(inputPath) {
		return "", fmt.Errorf("invalid control characters in path")
	}
	cleanBase := filepath.Clean(baseDir)
	absBase, err := filepath.Abs(cleanBase)
	if err != nil {
		return "", err
	}
	if realBase, err := filepath.EvalSymlinks(absBase); err == nil {
		absBase = realBase
	}

	cleanedInput := filepath.Clean(inputPath)
	var candidate string
	if filepath.IsAbs(cleanedInput) {
		candidate = cleanedInput
	} else {
		candidate = filepath.Join(absBase, cleanedInput)
	}
	absCand, err := filepath.Abs(candidate)
	if err != nil {
		return "", err
	}
	if realCand, err := filepath.EvalSymlinks(absCand); err == nil {
		absCand = realCand
	} else {
		parent := filepath.Dir(absCand)
		if realParent, pErr := filepath.EvalSymlinks(parent); pErr == nil {
			absCand = filepath.Join(realParent, filepath.Base(absCand))
		}
	}

	rel, err := filepath.Rel(absBase, absCand)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path %q escapes base directory", inputPath)
	}
	return absCand, nil
}

// ValidateCallbackURL validates outbound webhook/callback URLs against unsupported schemes,
// cloud metadata IPs, and self-referential /__mockctl/webhooks loopback traps.
func ValidateCallbackURL(rawURL string, selfPort int) error {
	if HasCRLF(rawURL) {
		return fmt.Errorf("URL contains illegal control characters")
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return fmt.Errorf("invalid URL format")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("unsupported URL scheme %q: only http and https are allowed", u.Scheme)
	}

	host := strings.ToLower(u.Hostname())
	if host == "metadata.google.internal" {
		return fmt.Errorf("blocked metadata host %q", host)
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLinkLocalUnicast() {
		return fmt.Errorf("blocked link-local/metadata IP %q", host)
	}

	// Guard against self-referential webhook loops back to Mockctl webhook control endpoints
	isLoopbackHost := host == "localhost" || host == "127.0.0.1" || host == "::1" || host == "0.0.0.0"
	if selfPort > 0 && isLoopbackHost && u.Port() == fmt.Sprintf("%d", selfPort) {
		if strings.HasPrefix(u.Path, "/__mockctl/webhooks") {
			return fmt.Errorf("blocked self-referential webhook loop to %s", u.Path)
		}
	}
	return nil
}

// MaskSensitiveQuery redacts API keys and secret query parameters from query strings for safe logging.
func MaskSensitiveQuery(rawQuery string) string {
	if rawQuery == "" {
		return ""
	}
	vals, err := url.ParseQuery(rawQuery)
	if err != nil {
		return SanitizeANSI(rawQuery)
	}
	sensitiveKeys := map[string]bool{
		"api_key": true, "apikey": true, "x-api-key": true,
		"token": true, "access_token": true, "secret": true,
		"password": true, "auth": true,
	}
	for k := range vals {
		if sensitiveKeys[strings.ToLower(k)] {
			vals[k] = []string{"[REDACTED]"}
		} else {
			for i, v := range vals[k] {
				vals[k][i] = SanitizeANSI(v)
			}
		}
	}
	return vals.Encode()
}
