package runtime

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	sizePattern  = regexp.MustCompile(`(?i)^(\d+(?:\.\d+)?)\s*(b|kb|mb|gb)?$`)
	speedPattern = regexp.MustCompile(`(?i)^(\d+(?:\.\d+)?)\s*(bps|kbps|mbps|b/s|kb/s|mb/s)?$`)
)

// ExtractSyntheticSizeAndSpeed parses ?__size= / Prefer: download-size= and ?__speed= / Prefer: download-speed=.
func ExtractSyntheticSizeAndSpeed(r *http.Request) (int64, int64, bool) {
	sizeStr := r.URL.Query().Get("__size")
	speedStr := r.URL.Query().Get("__speed")

	if prefer := r.Header.Get("Prefer"); prefer != "" {
		for _, part := range strings.Split(prefer, ",") {
			part = strings.TrimSpace(part)
			if strings.HasPrefix(part, "download-size=") {
				raw := strings.Trim(strings.TrimPrefix(part, "download-size="), "\"")
				if sizeStr == "" {
					sizeStr = raw
				}
			} else if strings.HasPrefix(part, "download-speed=") {
				raw := strings.Trim(strings.TrimPrefix(part, "download-speed="), "\"")
				if speedStr == "" {
					speedStr = raw
				}
			}
		}
	}

	if sizeStr == "" && speedStr == "" {
		return 0, 0, false
	}

	size := parseSyntheticSize(sizeStr)
	if size <= 0 && sizeStr != "" {
		return 0, 0, false
	}
	if size <= 0 && speedStr != "" {
		// Default to 1MB if speed is requested without size
		size = 1024 * 1024
	}

	speed := parseSpeedRate(speedStr)
	return size, speed, true
}

// TryServeSyntheticStreaming streams synthetic pseudo-random bytes with bandwidth throttling (RFC 6.284).
func TryServeSyntheticStreaming(w http.ResponseWriter, r *http.Request, contentType string, status int) bool {
	size, speed, ok := ExtractSyntheticSizeAndSpeed(r)
	if !ok {
		return false
	}

	if contentType == "" || contentType == "application/json" {
		contentType = "application/octet-stream"
	}

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	w.Header().Set("X-Mockctl-Streaming", "synthetic")
	w.Header().Set("X-Mockctl-Download-Size", strconv.FormatInt(size, 10))
	if speed > 0 {
		w.Header().Set("X-Mockctl-Download-Speed", strconv.FormatInt(speed, 10))
	}
	ApplyContentDisposition(w, r, contentType)

	flusher, _ := w.(http.Flusher)
	w.WriteHeader(status)

	// Stream chunks using deterministic Xorshift generator
	chunkSize := int64(8192)
	if chunkSize > size {
		chunkSize = size
	}
	if chunkSize <= 0 {
		chunkSize = 1024
	}

	var sleepPerChunk time.Duration
	if speed > 0 {
		secFraction := float64(chunkSize) / float64(speed)
		sleepPerChunk = time.Duration(secFraction * float64(time.Second))
		if sleepPerChunk > 500*time.Millisecond {
			// Subdivide chunks for smoother throttled delivery
			chunkSize = speed / 10
			if chunkSize < 512 {
				chunkSize = 512
			}
			secFraction = float64(chunkSize) / float64(speed)
			sleepPerChunk = time.Duration(secFraction * float64(time.Second))
		}
	}

	state := uint64(0xcafe123456789abc)
	chunkBuf := make([]byte, chunkSize)

	remaining := size
	ctx := r.Context()

	for remaining > 0 {
		select {
		case <-ctx.Done():
			return true
		default:
		}

		toWrite := chunkSize
		if toWrite > remaining {
			toWrite = remaining
		}

		for i := int64(0); i < toWrite; i++ {
			state ^= state << 13
			state ^= state >> 7
			state ^= state << 17
			chunkBuf[i] = byte(state) // #nosec G115 -- intentional truncation when filling pseudo-random chunk
		}

		if _, err := w.Write(chunkBuf[:toWrite]); err != nil {
			return true
		}
		if flusher != nil {
			flusher.Flush()
		}

		remaining -= toWrite

		if sleepPerChunk > 0 && remaining > 0 {
			time.Sleep(sleepPerChunk)
		}
	}

	return true
}

func parseSyntheticSize(s string) int64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	m := sizePattern.FindStringSubmatch(s)
	if len(m) == 0 {
		if v, err := strconv.ParseInt(s, 10, 64); err == nil {
			return v
		}
		return 0
	}
	num, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0
	}
	unit := strings.ToUpper(m[2])
	switch unit {
	case "GB":
		return int64(num * 1024 * 1024 * 1024)
	case "MB":
		return int64(num * 1024 * 1024)
	case "KB":
		return int64(num * 1024)
	default:
		return int64(num)
	}
}

func parseSpeedRate(s string) int64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	m := speedPattern.FindStringSubmatch(s)
	if len(m) == 0 {
		if v, err := strconv.ParseInt(s, 10, 64); err == nil {
			return v
		}
		return 0
	}
	num, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0
	}
	unit := strings.ToLower(m[2])
	switch unit {
	case "mbps":
		return int64((num * 1000 * 1000) / 8)
	case "kbps":
		return int64((num * 1000) / 8)
	case "mb/s":
		return int64(num * 1024 * 1024)
	case "kb/s":
		return int64(num * 1024)
	case "bps", "b/s":
		return int64(num)
	default:
		return int64((num * 1000) / 8) // default kbps
	}
}
