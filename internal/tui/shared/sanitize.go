package shared

import core "github.com/mockctl-hq/mockctl/internal/shared"

// SanitizeANSI strips all ANSI escape codes, OSC sequences, and control characters
// from a raw string. This is CRITICAL for preventing Terminal Injection (ANSI spoofing)
// and OS Clipboard Hijacking (OSC 52) when rendering untrusted telemetry payloads.
func SanitizeANSI(raw string) string {
	return core.SanitizeANSI(raw)
}
