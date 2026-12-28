package app

import (
	"encoding/json"
	"net/http"
)

// handleStateImport replaces in-memory state from a JSON fixture (POST /__mockctl/state).
func handleStateImport(w http.ResponseWriter, r *http.Request, s *HeadlessServer) {

	if s.memoryStore == nil {
		writeAdminError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "State store unavailable")
		return
	}
	maxState := int64(50 * 1024 * 1024)
	if s.opts.MaxBodyBytes > 0 && s.opts.MaxBodyBytes < maxState {
		maxState = s.opts.MaxBodyBytes
	}
	bodyReader, err := ReadStateBody(r, maxState)
	if err != nil {
		writeAdminError(w, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}
	var snapshot map[string]map[string]map[string]any
	dec := json.NewDecoder(bodyReader)
	dec.UseNumber()
	if err := dec.Decode(&snapshot); err != nil {
		if writePayloadTooLargeIfMaxBytes(w, r, err) {
			return
		}
		writeAdminError(w, http.StatusBadRequest, "INVALID_JSON", "invalid state JSON")
		return
	}
	s.memoryStore.LoadSnapshot(snapshot)
	imported := 0
	for _, coll := range snapshot {
		imported += len(coll)
	}
	writeAdminData(w, http.StatusOK, map[string]any{"imported": imported, "restored": true, "collections": len(snapshot)})
}
