package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

func (e *RuntimeEngine) checkPreconditions(ctx context.Context, w http.ResponseWriter, r *http.Request, collection, id string) bool {
	ifMatch := r.Header.Get("If-Match")
	ifUnmod := r.Header.Get("If-Unmodified-Since")
	if ifMatch == "" && ifUnmod == "" {
		return true
	}

	existing, err := e.state.Get(ctx, collection, id)
	if err != nil {
		e.sendReqError(w, r, "PRECONDITION_FAILED", "Resource precondition failed", http.StatusPreconditionFailed)
		return false
	}

	if ifMatch != "" {
		if ifMatch == "*" {
			return true
		}
		existingBytes, _ := json.Marshal(existing)
		hash := sha256.Sum256(existingBytes)
		activeETag := fmt.Sprintf("%x", hash[:4])
		matched := false
		for _, tag := range strings.Split(ifMatch, ",") {
			tag = strings.TrimSpace(tag)
			if strings.HasPrefix(tag, "W/") || strings.HasPrefix(tag, "w/") {
				continue
			}
			if strings.Trim(tag, "\"") == activeETag {
				matched = true
				break
			}
		}
		if !matched {
			e.sendReqError(w, r, "PRECONDITION_FAILED", "Resource ETag does not match If-Match precondition header", http.StatusPreconditionFailed)
			return false
		}
		return true
	}

	if ifUnmod != "" {
		if uTime, err := http.ParseTime(ifUnmod); err == nil {
			var modTime time.Time
			if upStr, ok := existing["updatedAt"].(string); ok {
				if t, err := time.Parse(time.RFC3339, upStr); err == nil {
					modTime = t
				}
			}
			if !modTime.IsZero() && modTime.After(uTime) {
				e.sendReqError(w, r, "PRECONDITION_FAILED", "Resource was modified since If-Unmodified-Since timestamp", http.StatusPreconditionFailed)
				return false
			}
		}
	}
	return true
}
