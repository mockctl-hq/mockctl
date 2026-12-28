package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/generator"
	"github.com/mockctl-hq/mockctl/internal/shared"
	"github.com/mockctl-hq/mockctl/internal/storage"
)

type txCommittedEvent struct {
	Session    string
	Collection string
	ID         string
	Method     string
	OldDoc     map[string]any
	NewDoc     map[string]any
}

func txSessionContext(r *http.Request) context.Context {
	ctx := r.Context()
	if shared.SessionFromContext(ctx) == "" {
		if sess := strings.TrimSpace(r.Header.Get("X-Mockctl-Session")); sess != "" {
			ctx = shared.ContextWithSession(ctx, sess)
		}
	}
	return ctx
}

func findTxEndpoint(def *generator.RuntimeDefinition, collection, method string) (generator.EndpointHandler, bool) {
	if def == nil || collection == "" {
		return generator.EndpointHandler{}, false
	}
	cleanCol := strings.Trim(collection, "/")
	for _, ep := range def.Endpoints {
		if !strings.EqualFold(ep.Method, method) {
			continue
		}
		parts := strings.Split(strings.Trim(ep.Path, "/"), "/")
		if len(parts) == 0 {
			continue
		}
		last := parts[len(parts)-1]
		if method == http.MethodPost && last == cleanCol {
			return ep, true
		}
		if len(parts) >= 2 && strings.HasPrefix(last, "{") && parts[len(parts)-2] == cleanCol {
			return ep, true
		}
	}
	return generator.EndpointHandler{}, false
}

func validateTxSchema(ep generator.EndpointHandler, doc map[string]any) error {
	if ep.RequestValidator == nil || doc == nil {
		return nil
	}
	b, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	return ep.RequestValidator.ValidateJSON(b)
}

func checkTxForeignKeys(staged map[string]map[string]map[string]any, foreignKeys map[string]string, doc map[string]any) error {
	for fkField, target := range foreignKeys {
		val, ok := doc[fkField]
		if !ok || val == nil {
			continue
		}
		valStr := fmt.Sprint(val)
		if valStr == "" || valStr == "<nil>" {
			continue
		}
		parentCol := strings.Split(target, ".")[0]
		if parentCol == "" {
			continue
		}
		found := false
		for collKey, collMap := range staged {
			if collKey == parentCol || strings.HasSuffix(collKey, "/"+parentCol) {
				if rec, exists := collMap[valStr]; exists && rec != nil {
					if _, softDeleted := rec["deletedAt"]; !softDeleted {
						found = true
						break
					}
				}
			}
		}
		if !found {
			return fmt.Errorf("foreign key '%s=%s' references missing record in '%s'", fkField, valStr, parentCol)
		}
	}
	return nil
}

func commitTxSideEffects(s *HeadlessServer, events []txCommittedEvent) {
	for _, ev := range events {
		if s != nil {
			s.history().RecordMutationWithSession(ev.Session, ev.Collection, ev.ID, ev.Method, ev.OldDoc, ev.NewDoc)
		}
		if s == nil {
			continue
		}
		payload := map[string]any{"id": ev.ID, "collection": ev.Collection}
		if ev.NewDoc != nil {
			payload = storage.DeepCloneDoc(ev.NewDoc)
		}
		s.DispatchMatchingSubscribers(ev.Collection, payload)
	}
}
