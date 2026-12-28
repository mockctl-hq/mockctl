package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/mockctl-hq/mockctl/internal/runtime"
	"github.com/mockctl-hq/mockctl/internal/shared"
	"github.com/mockctl-hq/mockctl/internal/storage"
)

// TxOperation is a single insert, update, or delete operation in a transaction.
type TxOperation struct {
	Op         string         `json:"op"` // "insert", "update", "delete"
	Collection string         `json:"collection"`
	ID         string         `json:"id,omitempty"`
	Data       map[string]any `json:"data,omitempty"`
}

// TxRequest is an atomic multi-collection transaction request.
type TxRequest struct {
	Operations []TxOperation `json:"operations"`
}

type txRollbackError struct {
	Index      int
	Message    string
	Collection string
}

func (e *txRollbackError) Error() string { return e.Message }

func registerTransactionRoute(mux *http.ServeMux, s *HeadlessServer) {
	mux.HandleFunc("/__mockctl/tx", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			writeAdminMethodNotAllowed(w)
			return
		}
		if s.memoryStore == nil {
			writeAdminError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "state store unavailable")
			return
		}

		var req TxRequest
		dec := json.NewDecoder(r.Body)
		dec.UseNumber()
		if err := dec.Decode(&req); err != nil {
			writeAdminError(w, http.StatusBadRequest, "INVALID_JSON", "invalid JSON body")
			return
		}

		s.mu.RLock()
		def := s.runtimeDef
		s.mu.RUnlock()
		txCtx := txSessionContext(r)
		var committed []txCommittedEvent

		err := s.memoryStore.RunTransaction(txCtx, func(staged map[string]map[string]map[string]any) error {
			committed = committed[:0]
			for i, op := range req.Operations {
				if op.Collection == "" {
					return &txRollbackError{Index: i, Message: "missing collection name"}
				}
				collMap, ok := staged[op.Collection]
				if !ok {
					collMap = make(map[string]map[string]any)
					staged[op.Collection] = collMap
				}

				switch op.Op {
				case "insert":
					ep, hasEP := findTxEndpoint(def, op.Collection, http.MethodPost)
					pk := "id"
					if hasEP && ep.PrimaryKeyField != "" {
						pk = ep.PrimaryKeyField
					}
					id := op.ID
					if id == "" && op.Data != nil {
						if idVal, ok := op.Data[pk]; ok && idVal != nil {
							id = fmt.Sprint(idVal)
						} else if idVal, ok := op.Data["id"]; ok && idVal != nil {
							id = fmt.Sprint(idVal)
						}
					}
					if id == "" {
						id = fmt.Sprintf("tx_gen_%d", i)
					}
					if _, exists := collMap[id]; exists {
						return &txRollbackError{Index: i, Collection: op.Collection, Message: fmt.Sprintf("document with ID '%s' already exists in collection '%s'", id, op.Collection)}
					}
					doc := storage.DeepCloneDoc(op.Data)
					if doc == nil {
						doc = make(map[string]any)
					}
					if hasEP {
						for dk, dv := range ep.DefaultBodyProps {
							if _, exists := doc[dk]; !exists {
								doc[dk] = dv
							}
						}
					}
					doc[pk] = id
					doc["id"] = id
					nowStr := s.now().UTC().Format(time.RFC3339)
					if _, exists := doc["createdAt"]; !exists {
						doc["createdAt"] = nowStr
					}
					if _, exists := doc["updatedAt"]; !exists {
						doc["updatedAt"] = nowStr
					}
					if hasEP {
						if sErr := validateTxSchema(ep, op.Data); sErr != nil {
							return &txRollbackError{Index: i, Collection: op.Collection, Message: sErr.Error()}
						}
						if len(ep.UniqueFields) > 0 || len(ep.UniqueTogether) > 0 {
							if uErr := runtime.CheckStagedUniqueness(collMap, id, doc, ep.UniqueFields, ep.UniqueTogether); uErr != nil {
								return &txRollbackError{Index: i, Collection: op.Collection, Message: uErr.Error()}
							}
						}
						if len(ep.ForeignKeys) > 0 {
							if fkErr := checkTxForeignKeys(staged, ep.ForeignKeys, doc); fkErr != nil {
								return &txRollbackError{Index: i, Collection: op.Collection, Message: fkErr.Error()}
							}
						}
					}
					collMap[id] = doc
					committed = append(committed, txCommittedEvent{Session: shared.SessionFromContext(txCtx), Collection: op.Collection, ID: id, Method: http.MethodPost, NewDoc: storage.DeepCloneDoc(doc)})

				case "update":
					if op.ID == "" {
						return &txRollbackError{Index: i, Collection: op.Collection, Message: "update requires non-empty id"}
					}
					existing, exists := collMap[op.ID]
					if !exists {
						return &txRollbackError{Index: i, Collection: op.Collection, Message: fmt.Sprintf("document with ID '%s' not found in collection '%s'", op.ID, op.Collection)}
					}
					ep, hasEP := findTxEndpoint(def, op.Collection, http.MethodPatch)
					if !hasEP {
						ep, hasEP = findTxEndpoint(def, op.Collection, http.MethodPut)
					}
					oldClone := storage.DeepCloneDoc(existing)
					merged := storage.DeepCloneDoc(existing)
					if runtime.HasNumericDirectives(op.Data, nil) {
						patched, dErr := runtime.ApplyNumericDirectives(merged, op.Data, nil)
						if dErr != nil {
							return &txRollbackError{Index: i, Collection: op.Collection, Message: dErr.Error()}
						}
						for k, v := range patched {
							if k != "id" {
								merged[k] = storage.DeepCloneValue(v)
							}
						}
					}
					for k, v := range op.Data {
						if k != "id" && k != "$inc" && k != "$dec" {
							merged[k] = storage.DeepCloneValue(v)
						}
					}
					merged["updatedAt"] = s.now().UTC().Format(time.RFC3339)
					if hasEP {
						if !runtime.HasNumericDirectives(op.Data, nil) {
							if sErr := validateTxSchema(ep, merged); sErr != nil {
								return &txRollbackError{Index: i, Collection: op.Collection, Message: sErr.Error()}
							}
						}
						if len(ep.UniqueFields) > 0 || len(ep.UniqueTogether) > 0 {
							if uErr := runtime.CheckStagedUniqueness(collMap, op.ID, merged, ep.UniqueFields, ep.UniqueTogether); uErr != nil {
								return &txRollbackError{Index: i, Collection: op.Collection, Message: uErr.Error()}
							}
						}
						if len(ep.ForeignKeys) > 0 {
							if fkErr := checkTxForeignKeys(staged, ep.ForeignKeys, merged); fkErr != nil {
								return &txRollbackError{Index: i, Collection: op.Collection, Message: fkErr.Error()}
							}
						}
					}
					collMap[op.ID] = merged
					committed = append(committed, txCommittedEvent{Session: shared.SessionFromContext(txCtx), Collection: op.Collection, ID: op.ID, Method: http.MethodPatch, OldDoc: oldClone, NewDoc: storage.DeepCloneDoc(merged)})

				case "delete":
					if op.ID == "" {
						return &txRollbackError{Index: i, Collection: op.Collection, Message: "delete requires non-empty id"}
					}
					existing, exists := collMap[op.ID]
					if !exists {
						return &txRollbackError{Index: i, Collection: op.Collection, Message: fmt.Sprintf("document with ID '%s' not found in collection '%s'", op.ID, op.Collection)}
					}
					oldClone := storage.DeepCloneDoc(existing)
					ep, hasEP := findTxEndpoint(def, op.Collection, http.MethodDelete)
					if hasEP && ep.SoftDelete {
						existing["deletedAt"] = s.now().UTC().Format(time.RFC3339)
					} else {
						delete(collMap, op.ID)
					}
					committed = append(committed, txCommittedEvent{Session: shared.SessionFromContext(txCtx), Collection: op.Collection, ID: op.ID, Method: http.MethodDelete, OldDoc: oldClone})

				default:
					return &txRollbackError{Index: i, Collection: op.Collection, Message: fmt.Sprintf("unknown operation '%s': must be insert, update, or delete", op.Op)}
				}
			}
			return nil
		})
		if err == nil {
			commitTxSideEffects(s, committed)
		}
		if err != nil {
			w.WriteHeader(http.StatusUnprocessableEntity)
			if rbErr, ok := err.(*txRollbackError); ok {
				resp := map[string]any{
					"error":                  "TRANSACTION_ROLLED_BACK",
					"failed_operation_index": rbErr.Index,
					"message":                rbErr.Message,
				}
				if rbErr.Collection != "" {
					resp["collection"] = rbErr.Collection
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"success": false,
					"error": map[string]any{
						"code":    "TRANSACTION_ROLLED_BACK",
						"message": rbErr.Message,
						"status":  http.StatusUnprocessableEntity,
					},
					"failed_operation_index": resp["failed_operation_index"],
					"collection":             resp["collection"],
				})
				return
			}
			writeAdminError(w, http.StatusUnprocessableEntity, "TRANSACTION_ROLLED_BACK", err.Error())
			return
		}

		writeAdminData(w, http.StatusOK, map[string]any{
			"status":           "committed",
			"operations_count": len(req.Operations),
		})
	})
}
