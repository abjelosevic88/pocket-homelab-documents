package server

import (
	"net/http"
	"strconv"
	"strings"
	"unicode"

	core "github.com/abjelosevic88/pocket-homelab-core/sdk"
	"github.com/abjelosevic88/pocket-homelab-documents/internal/store"
)

// records is the listed-fields route (docs/records.md in pocket-homelab-core,
// scope pocket:records): for a reader that analyses, such as Pocket
// Insights, each document's metadata only. Never the text read from it
// (OCR), its notes, its file, its original file name or anything on disk:
// those are simply not listed, so the SDK leaves them out.
var records = &core.Records{
	Schema: "1",
	Meta: func(r *http.Request) (map[string]any, error) {
		return map[string]any{"app": "pocket-documents", "version": Version}, nil
	},
	Kinds: []core.RecordKind{{
		Kind: "document",
		Fields: []string{"id", "title", "document_type", "correspondent", "created", "added_at", "modified_at",
			"tags[]", "page_count", "mime", "size", "amount", "currency"},
	}},
}

// recordDoc is one document as the route lists it (before the SDK cuts it
// down to the listed fields; nothing else is put in here anyway).
type recordDoc struct {
	ID            int64    `json:"id"`
	Title         string   `json:"title"`
	DocumentType  string   `json:"document_type,omitempty"`
	Correspondent string   `json:"correspondent,omitempty"`
	Created       string   `json:"created"`
	AddedAt       string   `json:"added_at"`
	ModifiedAt    string   `json:"modified_at"`
	Tags          []string `json:"tags"`
	PageCount     int      `json:"page_count"`
	Mime          string   `json:"mime"`
	Size          int64    `json:"size"`
	Amount        *float64 `json:"amount,omitempty"`
	Currency      string   `json:"currency,omitempty"`
}

// recordsHandler serves the route for this server (the shared declaration
// with this server's List).
func (s *Server) recordsHandler() http.HandlerFunc {
	rs := *records
	rs.Kinds = []core.RecordKind{records.Kinds[0]}
	rs.Kinds[0].List = s.listRecordDocuments
	return rs.Handler()
}

func (s *Server) listRecordDocuments(r *http.Request) (map[string]any, error) {
	ctx, uid := r.Context(), me(r)
	docs, err := s.store.RecordDocuments(ctx, uid)
	if err != nil {
		return nil, err
	}
	names := s.store.Names(ctx, uid)
	out := make(map[string]any, len(docs))
	for _, d := range docs {
		rd := recordDoc{ID: d.ID, Title: d.Title, Created: d.Created, AddedAt: d.AddedAt, ModifiedAt: d.ModifiedAt,
			Tags: []string{}, PageCount: d.PageCount, Mime: d.Mime, Size: d.Size}
		if d.DocumentTypeID != nil {
			rd.DocumentType = names.Types[*d.DocumentTypeID]
		}
		if d.CorrespondentID != nil {
			rd.Correspondent = names.Correspondents[*d.CorrespondentID]
		}
		for _, t := range d.Tags {
			if n := names.Tags[t]; n != "" {
				rd.Tags = append(rd.Tags, n)
			}
		}
		rd.Amount, rd.Currency = docAmount(d.Fields, names.Fields)
		out[strconv.FormatInt(d.ID, 10)] = rd
	}
	return out, nil
}

// docAmount is the document's first money field with a value (a custom
// field of type monetary): the amount in major units and its currency (the
// one written with the value, as Paperless-ngx does "EUR12.50", else the
// field's own currency).
func docAmount(values []store.FieldValue, fields map[int64]store.CustomField) (*float64, string) {
	for _, fv := range values {
		f, ok := fields[fv.FieldID]
		if !ok || f.DataType != "monetary" {
			continue
		}
		v := strings.TrimSpace(fv.Value)
		cur := ""
		if i := strings.IndexFunc(v, func(r rune) bool { return !unicode.IsLetter(r) }); i == 3 {
			cur, v = v[:3], v[3:]
		} else if n := len(v); n > 3 && strings.IndexFunc(v[n-3:], func(r rune) bool { return !unicode.IsLetter(r) }) < 0 {
			cur, v = v[n-3:], v[:n-3]
		}
		num, err := strconv.ParseFloat(plainNumber(v), 64)
		if err != nil || strings.TrimSpace(v) == "" {
			continue
		}
		if cur == "" {
			cur = fieldExtra(f).Currency
		}
		return &num, strings.ToUpper(cur)
	}
	return nil, ""
}
