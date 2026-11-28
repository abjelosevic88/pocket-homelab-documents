package server

import (
	"net/http"
	"os"
	"strings"
	"testing"
)

// Pocket Core's "Attach from Pocket" lists only the person's own documents,
// newest first or by words, keeps to the kinds of file asked for and pages on.
func TestPocketAttach(t *testing.T) {
	h, _ := capHarness(t)
	_, aliceTok := h.user("alice@example.com")
	bob, bobTok := h.user("bob@example.com")

	lease := h.file(aliceTok, "Flat lease", "The tenant pays the rent on the first of every month.", map[string]any{"created": "2025-01-01"})
	scan := h.file(aliceTok, "Receipt scan", "Coffee and cake.", nil)
	sofa := h.file(aliceTok, "Sofa invoice", "Thank you for buying the Ektorp sofa.", map[string]any{"created": "2026-03-14"})
	// what each one hands over: the archived PDF, a picture, a plain text
	h.set(lease, "has_archive", "1")
	h.set(lease, "archive_size", "4096")
	h.set(scan, "has_archive", "0")
	h.set(scan, "mime", "image/jpeg")
	h.set(sofa, "has_archive", "0")
	h.set(sofa, "mime", "text/plain")
	h.set(lease, "added_at", "2026-01-01T10:00:00Z")
	h.set(scan, "added_at", "2026-01-02T10:00:00Z")
	h.set(sofa, "added_at", "2026-01-03T10:00:00Z")
	// bob's own document, and one alice shared with him
	h.file(bobTok, "Bob's payslip", "Salary for March, the rent is paid.", nil)
	if code := h.do(aliceTok, "POST", "/api/v1/documents/"+itoa(lease.ID)+"/shared_with", map[string]any{"user_id": bob.ID, "level": "view"}, nil); code != 200 {
		t.Fatalf("share → %d", code)
	}

	// nothing asked: the newest added first, each with its address and file
	res := h.ask(aliceTok, "/api/v1/pocket/attach")
	if got := titles(t, res); got != "Sofa invoice | Receipt scan | Flat lease" {
		t.Fatalf("newest first: %s", got)
	}
	if it := capItem(t, res, "Flat lease"); it["id"] != itoa(lease.ID) || it["kind"] != "document" || it["mime"] != "application/pdf" || it["size"] != float64(4096) ||
		it["url"] != "/documents/"+itoa(lease.ID) || it["date"] != "2025-01-01" {
		t.Fatalf("lease: %v", it)
	}
	if it := capItem(t, res, "Receipt scan"); it["mime"] != "image/jpeg" {
		t.Fatalf("scan: %v", it)
	}

	// only the person's own: bob sees his payslip, not alice's lease she shared with him
	if got := titles(t, h.ask(bobTok, "/api/v1/pocket/attach")); got != "Bob's payslip" {
		t.Fatalf("bob: %s", got)
	}
	if got := titles(t, h.ask(bobTok, "/api/v1/pocket/attach?q=rent")); got != "Bob's payslip" {
		t.Fatalf("bob by words: %s", got)
	}
	// and through Core's pick token the same
	if got := titles(t, h.ask("pcx_bob_attach", "/api/v1/pocket/attach")); got != "Bob's payslip" {
		t.Fatalf("bob through the pick token: %s", got)
	}
	if got := titles(t, h.ask("pcx_alice_attach", "/api/v1/pocket/attach?q=rent")); got != "Flat lease" {
		t.Fatalf("alice by words through the pick token: %s", got)
	}

	// the kinds of file asked for
	if got := titles(t, h.ask(aliceTok, "/api/v1/pocket/attach?accept=application/pdf")); got != "Flat lease" {
		t.Fatalf("pdf: %s", got)
	}
	if got := titles(t, h.ask(aliceTok, "/api/v1/pocket/attach?accept=image/*,application/pdf")); got != "Receipt scan | Flat lease" {
		t.Fatalf("images and pdf: %s", got)
	}
	if got := capItems(t, h.ask(aliceTok, "/api/v1/pocket/attach?accept=video/*")); len(got) != 0 {
		t.Fatalf("video: %v", got)
	}
	// a kind it does not hold
	if got := capItems(t, h.ask(aliceTok, "/api/v1/pocket/attach?kind=photo")); len(got) != 0 {
		t.Fatalf("photos: %v", got)
	}

	// page by page with the cursor, and the accept filter across pages
	p1 := h.ask(aliceTok, "/api/v1/pocket/attach?limit=2")
	next, _ := p1["next"].(string)
	if titles(t, p1) != "Sofa invoice | Receipt scan" || next == "" {
		t.Fatalf("page 1: %v", p1)
	}
	p2 := h.ask(aliceTok, "/api/v1/pocket/attach?limit=2&cursor="+next)
	if titles(t, p2) != "Flat lease" || p2["next"] != nil {
		t.Fatalf("page 2: %v", p2)
	}
	a1 := h.ask(aliceTok, "/api/v1/pocket/attach?limit=1&accept=image/*,application/pdf")
	an, _ := a1["next"].(string)
	if titles(t, a1) != "Receipt scan" || an == "" {
		t.Fatalf("accepted page 1: %v", a1)
	}
	if a2 := h.ask(aliceTok, "/api/v1/pocket/attach?limit=1&accept=image/*,application/pdf&cursor="+an); titles(t, a2) != "Flat lease" {
		t.Fatalf("accepted page 2: %v", a2)
	}
	if bad := h.ask(aliceTok, "/api/v1/pocket/attach?cursor=nope"); len(capItems(t, bad)) != 0 {
		t.Fatalf("bad cursor: %v", bad)
	}

	// a document in the trash is not offered
	h.do(aliceTok, "DELETE", "/api/v1/documents/"+itoa(sofa.ID), nil, nil)
	if got := titles(t, h.ask(aliceTok, "/api/v1/pocket/attach")); strings.Contains(got, "Sofa") {
		t.Fatalf("from the trash: %s", got)
	}

	// without signing in: 401
	if code := h.do("", "GET", "/api/v1/pocket/attach", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("no sign-in → %d", code)
	}
}

// The small picture: alice's own documents only.
func TestPocketAttachThumb(t *testing.T) {
	h, _ := capHarness(t)
	_, aliceTok := h.user("alice@example.com")
	_, bobTok := h.user("bob@example.com")
	d := h.file(aliceTok, "Flat lease", "The tenant pays the rent.", nil)
	jpeg := []byte{0xff, 0xd8, 0xff, 0xe0, 0, 0x10, 'J', 'F', 'I', 'F', 0}
	if err := os.WriteFile(h.s.thumbPath(d.ID), jpeg, 0o644); err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest("GET", h.ts.URL+"/api/v1/pocket/attach/"+itoa(d.ID)+"/thumb", nil)
	req.Header.Set("Authorization", "Bearer pcx_alice_attach")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("alice's thumb → %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	if code := h.do(bobTok, "GET", "/api/v1/pocket/attach/"+itoa(d.ID)+"/thumb", nil, nil); code != 404 {
		t.Fatalf("bob asks for alice's thumb → %d", code)
	}
	if code := h.do("pcx_bob_attach", "GET", "/api/v1/pocket/attach/"+itoa(d.ID)+"/thumb", nil, nil); code != 404 {
		t.Fatalf("bob's pick token asks for alice's thumb → %d", code)
	}
	// too big for a small picture
	if err := os.WriteFile(h.s.thumbPath(d.ID), make([]byte, attachThumbMax+1), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := h.do(aliceTok, "GET", "/api/v1/pocket/attach/"+itoa(d.ID)+"/thumb", nil, nil); code != 404 {
		t.Fatalf("big thumb → %d", code)
	}
}

// "Linked from" answers for the signed-in person, empty without Core links.
func TestPocketBacklinks(t *testing.T) {
	h := newHarness(t)
	_, aliceTok := h.user("alice@example.com")
	if res := h.ask(aliceTok, "/api/v1/pocket/backlinks?kind=document&id=1"); len(capItems(t, res)) != 0 {
		t.Fatalf("backlinks: %v", res)
	}
	if code := h.do("", "GET", "/api/v1/pocket/backlinks?kind=document&id=1", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("no sign-in → %d", code)
	}
}
