package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	core "github.com/abjelosevic88/pocket-homelab-core/sdk"
	"github.com/abjelosevic88/pocket-homelab-documents/internal/store"
)

// fakePocketAI is Pocket Core handing out the Documents → Pocket AI link
// token, and Pocket AI answering text generation the way 0.155.0+ does:
// background work only with an API key, clicks either way.
type fakePocketAI struct {
	mu         sync.Mutex
	key        bool   // the person saved an API key in Pocket AI
	old        bool   // Pocket AI before 0.155.0: no background field, no key state
	background []bool // the mark of every generation request, in order
	core, ai   *httptest.Server
}

func newFakePocketAI(t *testing.T) *fakePocketAI {
	t.Helper()
	f := &fakePocketAI{}
	f.ai = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.URL.Path == "/api/v1/inference/models" {
			out := map[string]any{"models": []any{}, "default_model": "opus", "default_name": "Opus"}
			if !f.old {
				out["api_key"], out["setup_url"] = f.key, "https://ai.example/settings/app-defaults#api-key"
			}
			_ = json.NewEncoder(w).Encode(out)
			return
		}
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		bg, has := in["background"].(bool)
		if has && f.old {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":"provide a prompt and system instructions totaling at most 300,000 bytes"}`)
			return
		}
		f.background = append(f.background, bg)
		if bg && !f.key {
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"error":"Add an API key in Pocket AI","code":"api_key_required","setup_url":"https://ai.example/settings/app-defaults#api-key"}`)
			return
		}
		ans, _ := json.Marshal(map[string]any{"title": "Racun Elektro 11-2026", "created": "2026-11-05", "tag_ids": []int64{}, "summary": "An electricity bill.", "reason": "bill"})
		_ = json.NewEncoder(w).Encode(map[string]any{"text": string(ans), "model": "claude-opus-5-5", "input_tokens": 10, "output_tokens": 5})
	}))
	t.Cleanup(f.ai.Close)
	f.core = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == "POST" && r.URL.Path == "/api/v1/links/token":
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "pcx_ai", "expires_in": 300, "scope": core.InferenceScope, "app": "ai", "url": f.ai.URL})
		case r.Method == "GET" && r.URL.Path == "/api/v1/links/status":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"app": "ai", "scope": core.InferenceScope, "state": "on", "on": true}})
		default:
			_, _ = io.WriteString(w, `{}`)
		}
	}))
	t.Cleanup(f.core.Close)
	return f
}

func (f *fakePocketAI) marks() []bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]bool(nil), f.background...)
}

func (f *fakePocketAI) set(key, old bool) {
	f.mu.Lock()
	f.key, f.old = key, old
	f.mu.Unlock()
}

// What the app does by itself goes to Pocket AI as background and waits for
// an API key there; what the person presses is not marked and runs at once.
func TestAutomaticAINeedsAPIKey(t *testing.T) {
	h := newHarness(t)
	u, tok := h.user("a@example.com")
	ctx := t.Context()
	fp := newFakePocketAI(t)
	h.s.core = core.New(fp.core.URL, core.Options{Token: "pca_test"})
	h.s.coreOK = true
	h.do(tok, "PUT", "/api/v1/settings", map[string]any{"ai_provider": "pocket", "ai_auto": true}, nil)

	var set map[string]any
	h.do(tok, "GET", "/api/v1/settings", nil, &set)
	if set["ai_api_key_missing"] != true || set["ai_pocket"] != true || !strings.Contains(set["ai_api_key_setup_url"].(string), "#api-key") {
		t.Fatalf("settings do not say the key is missing: %v %v %v", set["ai_api_key_missing"], set["ai_pocket"], set["ai_api_key_setup_url"])
	}

	// no key: the new document waits, nothing was sent on the Claude sign-in
	scan := "Scan " + store.Today() + " 21.19.txt"
	d, _ := h.upload(tok, scan, "ELEKTRO racun 05.11.2026 iznos 45,10 KM", nil)
	h.drain()
	rec, err := h.st.GetDocAI(ctx, d.ID)
	if err != nil || rec.Status != "pending" || rec.Attempts != 0 || !strings.Contains(rec.Error, "API key") {
		t.Fatalf("not waiting for a key: %+v %v", rec, err)
	}
	for _, bg := range fp.marks() {
		if !bg {
			t.Fatal("automatic filing sent as a click")
		}
	}
	if code := h.do(tok, "POST", "/api/v1/ai/backfill", map[string]any{}, nil); code != http.StatusForbidden {
		t.Fatalf("backfill without a key: %d", code)
	}

	// a key taken away since the last look: Pocket AI refuses, the document waits all the same
	h.s.aiKeys.set(u.ID, aiKeyState{uses: true, apiKey: true, at: time.Now()})
	dr, _ := h.upload(tok, "Scan "+store.Today()+" 21.20.txt", "ELEKTRO racun 05.11.2026 iznos 9,00 KM", nil)
	h.drain()
	if m := fp.marks(); len(m) != 1 || !m[0] {
		t.Fatalf("refused request: %v", m)
	}
	if rr, err := h.st.GetDocAI(ctx, dr.ID); err != nil || rr.Status != "pending" || rr.Attempts != 0 || !strings.Contains(rr.Error, "API key") {
		t.Fatalf("refused document not waiting: %+v %v", rr, err)
	}
	if !h.s.aiKeyStatus(ctx, u.ID).missing() {
		t.Fatal("the refusal was not remembered")
	}
	_, _ = h.st.DB.ExecContext(ctx, `DELETE FROM document_ai WHERE document_id = ?`, dr.ID)

	// the queue asks Pocket AI only once the key is there; tries are not used up
	_, _ = h.st.DB.ExecContext(ctx, `UPDATE document_ai SET next_try_at = ? WHERE document_id = ?`, store.Now(), d.ID)
	h.s.aiKeys.forget(u.ID)
	before := len(fp.marks())
	if n := h.s.aiRound(ctx); n != 0 {
		t.Fatalf("round without a key took %d", n)
	}
	if rec, _ = h.st.GetDocAI(ctx, d.ID); rec.Status != "pending" || rec.Attempts != 0 || len(fp.marks()) != before {
		t.Fatalf("queue without a key: %+v, %d requests", rec, len(fp.marks())-before)
	}

	// a click works without a key, unmarked
	var res aiFillResult
	if code := h.do(tok, "POST", "/api/v1/documents/"+itoa(d.ID)+"/ai", map[string]any{}, &res); code != 200 || len(res.Applied) == 0 {
		t.Fatalf("Fill in with AI: %d %+v", code, res)
	}
	if m := fp.marks(); m[len(m)-1] {
		t.Fatal("a click sent as background")
	}

	// with a key the next document is filed by itself, marked background
	fp.set(true, false)
	h.s.aiKeys.forget(u.ID)
	d2, _ := h.upload(tok, "Scan "+store.Today()+" 21.25.txt", "ELEKTRO racun 05.11.2026 iznos 51,00 KM", nil)
	h.drain()
	rec2, err := h.st.GetDocAI(ctx, d2.ID)
	if err != nil || rec2.Status != "done" {
		t.Fatalf("with a key: %+v %v", rec2, err)
	}
	if m := fp.marks(); !m[len(m)-1] {
		t.Fatal("automatic filing with a key not marked background")
	}
	h.do(tok, "GET", "/api/v1/settings", nil, &set)
	if set["ai_api_key_missing"] != false {
		t.Fatal("settings still say the key is missing")
	}

	// an older Pocket AI: the document says to update it, not "300,000 bytes"
	fp.set(false, true)
	h.s.aiKeys.forget(u.ID)
	d3, _ := h.upload(tok, "Scan "+store.Today()+" 21.31.txt", "ELEKTRO racun 05.11.2026 iznos 12,00 KM", nil)
	h.drain()
	rec3, _ := h.st.GetDocAI(ctx, d3.ID)
	if rec3.Status != "error" || !strings.Contains(rec3.Error, "0.155.0") || strings.Contains(rec3.Error, "300,000") {
		t.Fatalf("old Pocket AI: %+v", rec3)
	}
}
