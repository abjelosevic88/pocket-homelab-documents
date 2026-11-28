package server

import (
	"net/http"
	"net/url"
	"os"
	"strconv"

	core "github.com/abjelosevic88/pocket-homelab-core/sdk"
	"github.com/abjelosevic88/pocket-homelab-documents/internal/store"
)

// Pocket Core's "Attach from Pocket" picker (docs/attach.md in
// pocket-homelab-core): another app attaches one of the person's documents by
// its address, nothing is copied. Only the person's own documents are listed,
// as for every linked app (docAccess): documents another account shared with
// them stay out.

// attachScan is how many documents one look at the list takes, and
// attachMaxScan how far one answer looks before it hands back a cursor.
const (
	attachScan    = 100
	attachMaxScan = 2000
)

// attachFile is what attaching a document hands over: the archived PDF when
// there is one (what the page shows and downloads), else the original.
func attachFile(d store.Document) (mime string, size int64) {
	if d.HasArchive {
		return "application/pdf", d.ArchiveSize
	}
	return firstNonEmpty(d.Mime, "application/octet-stream"), d.Size
}

// pocketAttach lists the person's documents: the newest added first, or for
// words the best match first, with the search box's filters (tag:, from:,
// type:…) working too. The cursor is how far into that list the last answer
// got.
func (s *Server) pocketAttach(r *http.Request, q core.AttachQuery) (*core.AttachResults, error) {
	out := &core.AttachResults{}
	if q.Kind != "" && q.Kind != "document" {
		return out, nil
	}
	offset := 0
	if q.Cursor != "" {
		n, err := strconv.Atoi(q.Cursor)
		if err != nil || n < 0 {
			return out, nil
		}
		offset = n
	}
	var f store.DocFilter
	if q.Q != "" {
		r2 := r.Clone(r.Context())
		r2.URL.RawQuery = url.Values{"q": {q.Q}, "sort": {"rank"}}.Encode()
		f, _ = s.listFilter(r2)
		f.Sort = "rank"
	} else {
		f = store.DocFilter{Sort: "-added"}
	}
	// never anyone else's, whatever the words asked for
	f.UserID, f.SharedWithMe, f.Trash, f.NoFacets, f.WithContent = me(r), false, false, true, false
	f.Limit = attachScan

	limit := max(1, min(q.Limit, 60))
	for scanned := 0; scanned < attachMaxScan; {
		f.Offset = offset
		docs, total, _, err := s.store.ListDocuments(r.Context(), f)
		if err != nil {
			return nil, err
		}
		for _, d := range docs {
			offset++
			scanned++
			mime, size := attachFile(d)
			if !q.Accepts(mime) {
				continue
			}
			out.Items = append(out.Items, core.AttachItem{ID: docKey(d), Kind: "document", Title: docTitle(d), Sub: docFrom(d),
				Mime: mime, Size: size, Date: firstNonEmpty(d.Created, d.AddedAt), URL: docURL(d), Thumb: d.HasThumb || d.PageCount > 0})
			if len(out.Items) == limit {
				if offset < total {
					out.Next = strconv.Itoa(offset)
				}
				return out, nil
			}
		}
		if len(docs) < attachScan || offset >= total {
			return out, nil
		}
	}
	// looked far enough for one answer: the picker asks on from here
	out.Next = strconv.Itoa(offset)
	return out, nil
}

// attachThumbMax is the biggest picture the thumb route hands out.
const attachThumbMax = 2 << 20

// pocketAttachThumb answers the small picture of one of the person's own
// documents: the thumbnail, else the first page.
func (s *Server) pocketAttachThumb(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "id")
	if id <= 0 {
		writeErr(w, http.StatusNotFound, "no such document")
		return
	}
	d, err := s.store.GetDocument(r.Context(), me(r), id, false)
	if err != nil || d.DeletedAt != nil {
		writeErr(w, http.StatusNotFound, "no such document")
		return
	}
	p := s.thumbPath(d.ID)
	if _, err := os.Stat(p); err != nil {
		if p, err = s.pageImage(r.Context(), d, 1); err != nil {
			writeErr(w, http.StatusNotFound, "no thumbnail")
			return
		}
	}
	if st, err := os.Stat(p); err != nil || st.Size() > attachThumbMax {
		writeErr(w, http.StatusNotFound, "no thumbnail")
		return
	}
	serveFile(w, r, p, "thumb.jpg", "image/jpeg", false)
}
