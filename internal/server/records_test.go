package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	core "github.com/abjelosevic88/pocket-homelab-core/sdk"
	"github.com/abjelosevic88/pocket-homelab-documents/internal/config"
	"github.com/abjelosevic88/pocket-homelab-documents/internal/store"
)

// recordsHarness starts Documents behind a fake Core whose
// pcx_<who>_<records|export|read> tokens are links acting for alice@ or bob@.
func recordsHarness(t *testing.T) *harness {
	t.Helper()
	coreSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/api/v1/auth/introspect" {
			io.WriteString(w, `{}`)
			return
		}
		var in struct {
			Token string `json:"token"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		parts := strings.SplitN(strings.TrimPrefix(in.Token, "pcx_"), "_", 2)
		if len(parts) != 2 {
			io.WriteString(w, `{"active":false}`)
			return
		}
		scope := map[string]string{"records": core.ScopeRecords, "export": core.ScopeMoveExport, "read": "documents:read"}[parts[1]]
		email := parts[0] + "@example.com"
		fmt.Fprintf(w, `{"active":true,"kind":"delegated","scope":%q,"audience":"documents","user":{"id":1,"sub":%q,"email":%q,"name":%q,"role":"member"},"app":{"id":9,"slug":"insights","name":"Pocket Insights"}}`, scope, email, email, parts[0])
	}))
	t.Cleanup(coreSrv.Close)
	return newHarness(t, func(c *config.Config) { c.CoreURL = coreSrv.URL })
}

const (
	recOCR     = "OCRSECRET Invoice no. 4711 for account IBAN DE00 1234"
	recOCR2    = "BOBSECRET payslip text"
	recNote    = "NOTESECRET paid by card on Friday"
	recOrigNam = "origname-secret-scan.txt"
)

// seedRecords gives alice two documents that fill every listed field and bob
// one of his own.
func seedRecords(t *testing.T, h *harness) (aTok string, docID int64) {
	t.Helper()
	_, aTok = h.user("alice@example.com")
	_, bTok := h.user("bob@example.com")
	var tag store.Tag
	h.do(aTok, "POST", "/api/v1/tags", map[string]any{"name": "Home"}, &tag)
	var corr, typ store.Named
	h.do(aTok, "POST", "/api/v1/correspondents", map[string]any{"name": "Demo Power Co"}, &corr)
	h.do(aTok, "POST", "/api/v1/document_types", map[string]any{"name": "Invoice"}, &typ)
	var field store.CustomField
	h.do(aTok, "POST", "/api/v1/custom_fields", map[string]any{"name": "Amount", "data_type": "monetary", "extra": map[string]any{"currency": "EUR"}}, &field)
	d, code := h.upload(aTok, recOrigNam, recOCR, nil)
	if code != 201 {
		t.Fatalf("upload %d", code)
	}
	d2, code := h.upload(aTok, "letter.txt", "a plain letter", nil)
	if code != 201 {
		t.Fatalf("upload %d", code)
	}
	if _, code := h.upload(bTok, "bob.txt", recOCR2, nil); code != 201 {
		t.Fatalf("upload %d", code)
	}
	h.drain()
	if code := h.do(aTok, "PUT", "/api/v1/documents/"+itoa(d.ID), map[string]any{"title": "Electricity invoice March", "created": "2026-03-14",
		"correspondent": corr.ID, "document_type": typ.ID, "tags": []int64{tag.ID}, "custom_fields": []map[string]any{{"field": field.ID, "value": "58.40"}}}, nil); code != 200 {
		t.Fatalf("update %d", code)
	}
	if code := h.do(aTok, "PUT", "/api/v1/documents/"+itoa(d2.ID), map[string]any{"title": "A letter", "created": "2026-04-02"}, nil); code != 200 {
		t.Fatalf("update %d", code)
	}
	if code := h.do(aTok, "POST", "/api/v1/documents/"+itoa(d.ID)+"/notes", map[string]any{"text": recNote}, nil); code != 201 && code != 200 {
		t.Fatalf("note %d", code)
	}
	return aTok, d.ID
}

func TestRecordsContract(t *testing.T) {
	h := recordsHarness(t)
	_, docID := seedRecords(t, h)
	code, raw := h.raw("pcx_alice_records", "GET", core.RecordsPath, "", nil)
	if code != 200 {
		t.Fatalf("records → %d %s", code, raw)
	}
	var out core.RecordList
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.Format != "pocket-records/1" || !out.Filtered || !out.Full || out.Meta["schema_version"] != "1" || out.Meta["app"] != "pocket-documents" {
		t.Fatalf("answer: %s", raw)
	}
	if len(out.Changes) != 2 {
		t.Fatalf("want alice's 2 documents, got %d: %s", len(out.Changes), raw)
	}
	seen := map[string]bool{}
	for _, c := range out.Changes {
		if c.Kind != "document" {
			t.Fatalf("kind %q", c.Kind)
		}
		for _, p := range core.RecordPaths(c.Record) {
			seen[p] = true
		}
	}
	for _, f := range records.Contract()["document"] {
		if !seen[f] {
			t.Errorf("listed field %q is in no record", f)
		}
	}
	for p := range seen {
		if !contains(records.Contract()["document"], p) {
			t.Errorf("unlisted field %q sent", p)
		}
	}
	var first map[string]any
	for _, c := range out.Changes {
		if c.ID == itoa(docID) {
			first = c.Record.(map[string]any)
		}
	}
	if first == nil || first["title"] != "Electricity invoice March" || first["correspondent"] != "Demo Power Co" || first["document_type"] != "Invoice" ||
		first["created"] != "2026-03-14" || first["amount"] != 58.4 || first["currency"] != "EUR" || first["mime"] != "text/plain" {
		t.Fatalf("record %v", first)
	}
	// never the text read from it, a note, the file or its name, nor bob's
	body := string(raw)
	d, err := h.st.GetDocument(t.Context(), 1, docID, true)
	if err != nil || d.Content != recOCR {
		t.Fatalf("the seeded document has no text: %v %+v", err, d)
	}
	file, err := os.ReadFile(h.s.originalPath(d))
	if err != nil || len(file) == 0 {
		t.Fatalf("the seeded file: %v", err)
	}
	if strings.Contains(body, string(file)) {
		t.Error("the answer carries the file's bytes")
	}
	for _, secret := range []string{"OCRSECRET", "IBAN", recOCR, "NOTESECRET", recNote, "origname-secret", "BOBSECRET", "bob.txt", h.dir} {
		if strings.Contains(body, secret) {
			t.Errorf("the answer carries %q", secret)
		}
	}
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// pocket:records reaches the route and nothing else; the export link does
// not reach the route.
func TestRecordsLinkScopes(t *testing.T) {
	h := recordsHarness(t)
	_, docID := seedRecords(t, h)
	id := itoa(docID)
	for _, c := range []struct {
		tok, method, path string
		want              int
	}{
		{"pcx_alice_records", "GET", core.RecordsPath, 200},
		{"pcx_alice_records", "GET", "/api/v1/export", 403},
		{"pcx_alice_records", "GET", core.PortablePath, 403},
		{"pcx_alice_records", "GET", "/api/v1/documents", 403},
		{"pcx_alice_records", "GET", "/api/v1/documents/" + id, 403},
		{"pcx_alice_records", "GET", "/api/v1/documents/" + id + "/text", 403},
		{"pcx_alice_records", "GET", "/api/v1/documents/" + id + "/download", 403},
		{"pcx_alice_records", "GET", "/api/v1/documents/" + id + "/notes", 403},
		{"pcx_alice_records", "GET", "/api/v1/pocket/search?q=invoice", 403},
		{"pcx_alice_records", "POST", core.RecordsPath, 405},
		{"pcx_alice_export", "GET", core.RecordsPath, 403},
		{"pcx_alice_read", "GET", core.RecordsPath, 403},
	} {
		if code, body := h.raw(c.tok, c.method, c.path, "application/json", nil); code != c.want {
			t.Errorf("%s %s %s → %d, want %d (%s)", c.tok, c.method, c.path, code, c.want, body)
		}
	}
	// bob's own link sees only bob's document
	_, raw := h.raw("pcx_bob_records", "GET", core.RecordsPath, "", nil)
	var out core.RecordList
	_ = json.Unmarshal(raw, &out)
	if len(out.Changes) != 1 || strings.Contains(string(raw), "Electricity") {
		t.Fatalf("bob: %s", raw)
	}
}

func TestDocAmount(t *testing.T) {
	fields := map[int64]store.CustomField{1: {ID: 1, DataType: "monetary", Extra: []byte(`{"currency":"BAM"}`)}, 2: {ID: 2, DataType: "string"}}
	for _, c := range []struct {
		vals []store.FieldValue
		amt  float64
		cur  string
	}{
		{[]store.FieldValue{{FieldID: 2, Value: "12"}, {FieldID: 1, Value: "58.40"}}, 58.4, "BAM"},
		{[]store.FieldValue{{FieldID: 1, Value: "EUR12.50"}}, 12.5, "EUR"},
		{[]store.FieldValue{{FieldID: 1, Value: "1.240,00 eur"}}, 1240, "EUR"},
		{[]store.FieldValue{{FieldID: 1, Value: ""}}, 0, ""},
	} {
		a, cur := docAmount(c.vals, fields)
		got := 0.0
		if a != nil {
			got = *a
		}
		if got != c.amt || cur != c.cur {
			t.Errorf("%v → %v %q", c.vals, got, cur)
		}
	}
}
