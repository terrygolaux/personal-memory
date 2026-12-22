package server

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"personal-memory/internal/memory"
	"strings"
	"time"
)

func graphWritePath(path string) bool {
	switch path {
	case shareListPath, sharePreviewPath, shareRevokePath, "/graph/api/write/entity", "/graph/api/write/relation", "/graph/api/write/relation/revise", "/graph/api/write/relation/properties", "/graph/api/write/attribute", "/graph/api/write/profile", "/graph/api/write/gift", "/graph/api/write/gift/revise", "/graph/api/write/memory", "/graph/api/write/memory/revise", "/graph/api/write/memory/delete", "/graph/api/write/assertion/delete":
		return true
	}
	return false
}

func (b *graphWeb) schemaWritable(r *http.Request) bool {
	if !b.c.WebWriteEnabled {
		return false
	}
	cookie, err := r.Cookie(graphSessionCookie)
	if err != nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	session, ok := b.sessions[cookie.Value]
	return ok && session.canManageSchema && session.expires.After(time.Now())
}

func (b *graphWeb) writable(r *http.Request) bool {
	if !b.c.WebWriteEnabled {
		return false
	}
	cookie, err := r.Cookie(graphSessionCookie)
	if err != nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	session, ok := b.sessions[cookie.Value]
	return ok && session.canWrite && session.expires.After(time.Now())
}

func (b *graphWeb) deletable(r *http.Request) bool {
	if !b.c.WebWriteEnabled {
		return false
	}
	cookie, err := r.Cookie(graphSessionCookie)
	if err != nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	session, ok := b.sessions[cookie.Value]
	return ok && session.canWrite && session.canDelete && session.expires.After(time.Now())
}

func decodeGraphWrite(w http.ResponseWriter, r *http.Request, target any) bool {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || r.URL.RawQuery != "" {
		graphError(w, 400, "INVALID_REQUEST")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 24000)
	d := json.NewDecoder(r.Body)
	d.UseNumber()
	d.DisallowUnknownFields()
	if d.Decode(target) != nil || d.Decode(new(any)) != io.EOF {
		graphError(w, 400, "INVALID_REQUEST")
		return false
	}
	return true
}

func graphWriteResult(w http.ResponseWriter, result any, err error) {
	if err == nil {
		writeJSON(w, 200, result)
		return
	}
	code := memory.Code(err)
	observeHTTPFailure(w, code, err)
	status := 400
	if code == "NOT_FOUND" {
		status = 404
	}
	if strings.Contains(code, "CONFLICT") || code == "STALE_PLAN" {
		status = 409
	}
	if code == "UNAVAILABLE" {
		status = 503
	}
	graphError(w, status, code)
}

func (b *graphWeb) writeAPI(w http.ResponseWriter, r *http.Request) {
	if !b.writable(r) {
		graphError(w, 403, "WRITE_FORBIDDEN")
		return
	}
	if r.Header.Get("Origin") != b.c.Origin || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		graphError(w, 403, "INVALID_ORIGIN")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	switch r.URL.Path {
	case "/graph/api/write/gift":
		b.writeGift(ctx, w, r)
	case "/graph/api/write/gift/revise":
		b.reviseGift(ctx, w, r)
	case "/graph/api/write/memory/delete", "/graph/api/write/assertion/delete":
		if !b.deletable(r) {
			graphError(w, 403, "DELETE_FORBIDDEN")
			return
		}
		var input memory.Delete
		if !decodeGraphWrite(w, r, &input) {
			return
		}
		store, ok := b.store.(memory.DomainStore)
		if !ok {
			graphError(w, 501, "UNSUPPORTED")
			return
		}
		category := "memory"
		if r.URL.Path == "/graph/api/write/assertion/delete" {
			category = "assertion"
		}
		receipt, err := store.DomainDelete(ctx, b.c.Subject, memory.DomainDelete{
			RequestKey: input.RequestKey,
			Objects:    []memory.DomainDeleteTarget{{Category: category, ID: input.ID, ExpectedVersion: input.ExpectedVersion}},
		})
		graphWriteResult(w, memory.Deleted{ID: input.ID, Deleted: receipt.Deleted}, err)
	case "/graph/api/write/relation/properties":
		if !b.schemaWritable(r) {
			graphError(w, 403, "WRITE_FORBIDDEN")
			return
		}
		var input memory.RelationPropertySchemaUpdate
		if !decodeGraphWrite(w, r, &input) {
			return
		}
		store, ok := b.store.(interface {
			UpdateRelationPropertySchema(context.Context, string, memory.RelationPropertySchemaUpdate) (memory.GraphType, error)
		})
		if !ok {
			graphError(w, 501, "UNSUPPORTED")
			return
		}
		input.Source.Client = "graph-web"
		out, err := store.UpdateRelationPropertySchema(ctx, b.c.Subject, input)
		graphWriteResult(w, out, err)
	case "/graph/api/write/entity":
		var input memory.EntityUpdate
		if !decodeGraphWrite(w, r, &input) {
			return
		}
		store, ok := b.store.(interface {
			UpdateEntity(context.Context, string, memory.EntityUpdate) (memory.Entity, error)
		})
		if !ok {
			graphError(w, 501, "UNSUPPORTED")
			return
		}
		input.Source.Client = "graph-web"
		out, err := store.UpdateEntity(ctx, b.c.Subject, input)
		graphWriteResult(w, out, err)
	case "/graph/api/write/relation", "/graph/api/write/attribute":
		var input memory.AssertionWrite
		if !decodeGraphWrite(w, r, &input) {
			return
		}
		if input.Kind != strings.TrimPrefix(r.URL.Path, "/graph/api/write/") {
			graphError(w, 400, "INVALID_REQUEST")
			return
		}
		store, ok := b.store.(memory.GraphStore)
		if !ok {
			graphError(w, 501, "UNSUPPORTED")
			return
		}
		input.Source.Client = "graph-web"
		out, err := store.RememberAssertion(ctx, b.c.Subject, input)
		graphWriteResult(w, out, err)
	case "/graph/api/write/profile":
		var input memory.ProfileUpdate
		if !decodeGraphWrite(w, r, &input) {
			return
		}
		if len(input.Delete) > 0 && !b.deletable(r) {
			graphError(w, 403, "DELETE_FORBIDDEN")
			return
		}
		store, ok := b.store.(interface {
			UpdateProfile(context.Context, string, memory.ProfileUpdate) (memory.DomainReceipt, error)
		})
		if !ok {
			graphError(w, 501, "UNSUPPORTED")
			return
		}
		input.Source.Client = "graph-web"
		out, err := store.UpdateProfile(ctx, b.c.Subject, input)
		graphWriteResult(w, out, err)
	case "/graph/api/write/relation/revise":
		var input struct {
			memory.AssertionRevision
			PropertyChanges map[string]any `json:"property_changes,omitempty"`
		}
		if !decodeGraphWrite(w, r, &input) {
			return
		}
		if input.Replacement.Kind != "relation" {
			graphError(w, 400, "INVALID_REQUEST")
			return
		}
		store, ok := b.store.(interface {
			memory.GraphStore
			ReviseAssertionWithPropertyChanges(context.Context, string, memory.AssertionRevision, map[string]any) (memory.Assertion, error)
		})
		if !ok {
			graphError(w, 501, "UNSUPPORTED")
			return
		}
		old, err := store.GetAssertion(ctx, b.c.Subject, input.ID)
		if err != nil {
			graphWriteResult(w, nil, err)
			return
		}
		if old.Assertion.Kind != "relation" {
			graphError(w, 400, "INVALID_REQUEST")
			return
		}
		input.Replacement.Source.Client = "graph-web"
		out, err := store.ReviseAssertionWithPropertyChanges(ctx, b.c.Subject, input.AssertionRevision, input.PropertyChanges)
		graphWriteResult(w, out, err)
	case "/graph/api/write/memory/revise":
		// Correct text, verified identity links and tags, preserving dates and evidence.
		var input struct {
			RequestKey      string           `json:"request_key"`
			ID              string           `json:"id"`
			ExpectedVersion int64            `json:"expected_version"`
			Text            string           `json:"text"`
			Entities        *[]memory.Entity `json:"entities,omitempty"`
			Tags            *[]string        `json:"tags,omitempty"`
		}
		if !decodeGraphWrite(w, r, &input) {
			return
		}
		if strings.TrimSpace(input.Text) == "" {
			graphError(w, 400, "INVALID_INPUT")
			return
		}
		if input.Entities != nil {
			if len(*input.Entities) > 20 {
				graphError(w, 400, "INVALID_REQUEST")
				return
			}
			for _, entity := range *input.Entities {
				if !memory.ValidID(entity.ID) {
					graphError(w, 400, "INVALID_REQUEST")
					return
				}
			}
		}
		out, err := b.store.Revise(ctx, b.c.Subject, memory.Revision{
			RequestKey: input.RequestKey, ID: input.ID, ExpectedVersion: input.ExpectedVersion,
			Text: input.Text, Entities: input.Entities, Tags: input.Tags, Source: memory.Source{OriginalText: input.Text, Client: "graph-web"},
		})
		graphWriteResult(w, out, err)
	case "/graph/api/write/memory":
		var input struct {
			Kind   string       `json:"kind"`
			Memory memory.Write `json:"memory"`
		}
		if !decodeGraphWrite(w, r, &input) {
			return
		}
		if input.Kind != "fact" && input.Kind != "event" && input.Kind != "decision" {
			graphError(w, 400, "INVALID_REQUEST")
			return
		}
		// Associated identities are optional; supplied IDs must be verified.
		// The store checks canonical name/kind and owner
		// inside its write transaction, after replaying an identical receipt.
		// Keep submitted labels stable so a retry still works after a rename.
		if len(input.Memory.Entities) > 20 {
			graphError(w, 400, "INVALID_REQUEST")
			return
		}
		for _, entity := range input.Memory.Entities {
			if !memory.ValidID(entity.ID) {
				graphError(w, 400, "INVALID_REQUEST")
				return
			}
		}
		input.Memory.Source.Client = "graph-web"
		out, err := b.store.Remember(ctx, b.c.Subject, input.Kind, input.Memory)
		graphWriteResult(w, out, err)
	default:
		http.NotFound(w, r)
	}
}
