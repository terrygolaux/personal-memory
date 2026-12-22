package server

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"personal-memory/internal/memory"
	"strings"
	"time"
)

const (
	sharePagePath    = "/graph/share/"
	shareReadPath    = "/graph/api/shared"
	shareListPath    = "/graph/api/shares"
	sharePreviewPath = "/graph/api/shares/preview"
	shareRevokePath  = "/graph/api/shares/revoke"
)

type sharedViewRequest struct {
	ID       string          `json:"id,omitempty"`
	Kind     string          `json:"kind,omitempty"`
	Settings json.RawMessage `json:"settings,omitempty"`
}

type sharedView struct {
	Kind     string `json:"kind"`
	Label    string `json:"label"`
	Settings any    `json:"settings"`
	Data     any    `json:"data"`
}

type shareIdentity struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Kind       string            `json:"kind"`
	GivenNames memory.GivenNames `json:"given_names,omitempty"`
	FamilyName string            `json:"family_name,omitempty"`
}

type shareFact struct {
	ID         string         `json:"id,omitempty"`
	Kind       string         `json:"kind,omitempty"`
	Type       string         `json:"type,omitempty"`
	SubjectID  string         `json:"subject_id,omitempty"`
	ObjectID   string         `json:"object_id,omitempty"`
	ContextID  string         `json:"context_id,omitempty"`
	Value      string         `json:"value,omitempty"`
	Properties map[string]any `json:"properties,omitempty"`
	Current    *bool          `json:"current_union,omitempty"`
}

// shareToken derives a link's token from a server secret, so that the owner can
// copy an active link again while SQLite only holds its hash. Without a secret
// there is nothing to derive from.
func (b *graphWeb) shareToken(id string) ([]byte, bool) {
	if b.c.WebClientSecret == "" {
		return nil, false
	}
	mac := hmac.New(sha256.New, []byte(b.c.WebClientSecret))
	mac.Write([]byte("personal-memory/graph-share/v1\x00" + b.c.Subject + "\x00" + id))
	return mac.Sum(nil), true
}

func shareURL(token []byte) string {
	return sharePagePath + "#" + base64.RawURLEncoding.EncodeToString(token)
}

type sharedViewProjector func(context.Context, memory.Store, string, memory.GraphShare) (sharedView, error)

// Adding a view requires a server-side projector and a client renderer. The
// guest endpoint never takes an identity, filter, field or cursor from a visitor.
var sharedViewProjectors = map[string]sharedViewProjector{
	"gifts": projectSharedGifts,
	"tree":  projectSharedFamily,
}

func invalidShare() error {
	return memory.Fail("INVALID_QUERY", "Invalid shared view settings.")
}

func decodeShareSettings(raw json.RawMessage, value any) bool {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '{' {
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	return decoder.Decode(value) == nil
}

func (b *graphWeb) sharedView(ctx context.Context, share memory.GraphShare) (sharedView, error) {
	project, ok := sharedViewProjectors[share.Kind]
	if !ok {
		return sharedView{}, invalidShare()
	}
	view, err := project(ctx, b.store, b.c.Subject, share)
	view.Kind = share.Kind
	return view, err
}

func (b *graphWeb) readSharedView(w http.ResponseWriter, r *http.Request) {
	if _, err := graphParams(r); err != nil {
		graphResult(w, nil, err)
		return
	}
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || len(raw) != 43 {
		graphError(w, 404, "NOT_FOUND")
		return
	}
	token, err := base64.RawURLEncoding.Strict().DecodeString(raw)
	if err != nil || len(token) != 32 {
		graphError(w, 404, "NOT_FOUND")
		return
	}
	store, ok := b.store.(memory.GraphShareStore)
	if !ok {
		graphError(w, 501, "UNSUPPORTED")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	hash := sha256.Sum256(token)
	share, err := store.GraphShareByToken(ctx, b.c.Subject, hash)
	if err != nil {
		graphResult(w, nil, err)
		return
	}
	view, err := b.sharedView(ctx, share)
	if err == nil {
		// If the link was revoked while reading the graph, discard the response.
		_, err = store.GraphShareByToken(ctx, b.c.Subject, hash)
	}
	graphResult(w, view, err)
}

func (b *graphWeb) manageGraphShares(w http.ResponseWriter, r *http.Request) {
	store, ok := b.store.(memory.GraphShareStore)
	if !ok {
		graphError(w, 501, "UNSUPPORTED")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if r.Method == http.MethodGet && r.URL.Path == shareListPath {
		if _, err := graphParams(r); err != nil {
			graphResult(w, nil, err)
			return
		}
		list, err := store.GraphShares(ctx, b.c.Subject)
		for i := range list {
			// Links made with a random token or an earlier secret do not match.
			if token, ok := b.shareToken(list[i].ID); ok {
				if hash := sha256.Sum256(token); bytes.Equal(hash[:], list[i].TokenHash) {
					list[i].URL = shareURL(token)
				}
			}
		}
		graphResult(w, list, err)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		graphError(w, 405, "METHOD_NOT_ALLOWED")
		return
	}
	if r.Header.Get("Origin") != b.c.Origin {
		graphError(w, 403, "INVALID_ORIGIN")
		return
	}
	var input sharedViewRequest
	if !decodeGraphWrite(w, r, &input) {
		return
	}
	byID := memory.ValidID(input.ID) && input.Kind == "" && len(input.Settings) == 0
	if r.URL.Path == shareRevokePath {
		if !byID {
			graphResult(w, nil, invalidShare())
			return
		}
		// Revocation is available to the authenticated owner even when graph
		// writes are disabled, so an active share can always be withdrawn.
		err := store.RevokeGraphShare(ctx, b.c.Subject, input.ID)
		graphResult(w, map[string]bool{"revoked": true}, err)
		return
	}
	if r.URL.Path == sharePreviewPath && byID {
		share, err := store.GraphShareByID(ctx, b.c.Subject, input.ID)
		if err != nil {
			graphResult(w, nil, err)
			return
		}
		view, err := b.sharedView(ctx, share)
		graphResult(w, view, err)
		return
	}
	if !b.writable(r) {
		graphError(w, 403, "WRITE_FORBIDDEN")
		return
	}
	if input.ID != "" {
		graphResult(w, nil, invalidShare())
		return
	}
	share := memory.GraphShare{Kind: input.Kind, Settings: input.Settings}
	view, err := b.sharedView(ctx, share)
	if err != nil || r.URL.Path == sharePreviewPath {
		graphResult(w, view, err)
		return
	}
	share.ID, share.Label = memory.UUID(), view.Label
	token, ok := b.shareToken(share.ID)
	if !ok {
		graphError(w, 503, "UNAVAILABLE")
		return
	}
	if err := store.CreateGraphShare(ctx, b.c.Subject, share, sha256.Sum256(token)); err != nil {
		graphResult(w, nil, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": share.ID, "url": shareURL(token)})
}
