# HTTP API

Everything the web app does goes through `/api/v1`. Authenticate with the session cookie, with `Authorization: Bearer <token>` (Settings → API tokens), or with `X-API-Key`. Every answer is scoped to the token's person.

## Documents

| | |
| --- | --- |
| `GET /documents?q=&tags=1,2&tags__none=&tags__any=&correspondent=&document_type=&storage_path=&created=2024&created_from=&created_to=&added=&inbox=1&untagged=1&favorite=1&status=&mime=&asn=&field=<id>:<value>&ids=&sort=-created&limit=50&offset=0&page=&content=1&no_facets=1` | `{results, count, facets, offset, limit, query}`. `q` takes the [search syntax](#search-syntax). `correspondent=none` for unset. Sort: `created added modified title asn size pages correspondent type notes rank` with `-` for descending. |
| `POST /documents` (multipart `document`, more than one allowed; fields `title created tags correspondent document_type storage_path asn allow_duplicates`) | 201 with the document (or `{results, added}` for several). 409 with `duplicate_of` when the same file is already in. Also `POST /documents/post_document` for Paperless clients, and a raw body with `X-File-Name`. |
| `GET /documents/{id}` | `{document (with content), prev, next, job?}` |
| `PUT /documents/{id} {title, content, correspondent, document_type, storage_path, asn, created, favorite, tags[], custom_fields[{field, value}], remove_inbox_tags}` | only the keys sent change |
| `DELETE /documents/{id}` · `POST …/restore` · `DELETE …/purge?force=1` | trash, back, gone |
| `GET /documents/{id}/download?original=1&inline=1` · `/preview` · `/thumb` · `/pages/{n}.jpg` · `/text` | the PDF/A (or original), inline, thumbnail, a page image, the text |
| `POST /documents/{id}/reprocess {mode: skip\|redo\|force, force_text}` | queue OCR again |
| `GET /documents/{id}/suggestions` · `POST …/suggestions/apply` | `{tags, correspondents, document_types, storage_paths, dates, confidence, trained_on}` |
| `GET /documents/{id}/similar?limit=` | documents sharing the most telling words |
| `GET/POST /documents/{id}/notes {text}` · `DELETE …/notes/{nid}` | |
| `GET /documents/{id}/history` | who changed what, when |
| `GET/POST /documents/{id}/shares {days, file: archive\|original}` · `GET /shares` · `DELETE /shares/{id}` | public links `/s/<token>` |
| `POST /documents/{id}/money {amount, currency, account_id, category_id, date, description, payee}` · `GET /money/status` | book in Pocket Money |
| `POST /documents/bulk {ids[], op, …}` | `op`: `add_tag` (`tag` or `add_tags[]`), `remove_tag`, `modify_tags {add_tags, remove_tags}`, `set_correspondent`, `set_document_type`, `set_storage_path`, `set_favorite`, `set_fields {custom_fields, remove_fields}`, `remove_inbox`, `delete`, `restore`, `purge`, `reprocess {mode}` |
| `GET /documents/next_asn` | |

## Pages, versions, sharing

| | |
| --- | --- |
| `POST /documents/{id}/pages {op: rotate\|delete\|split, pages[], degrees, title, remove}` | rotate (PDF or image; pages empty = all), remove pages, or split pages off into a new document (201 with it). The previous file is kept as a version and OCR runs again. |
| `POST /documents/merge {ids[], title, delete_originals}` | a new document from several PDFs |
| `POST /documents/{id}/replace` (multipart `document`) | a new file for the same document |
| `GET /documents/{id}/versions` · `GET …/versions/{n}/download` · `POST …/versions/{n}/restore` | earlier files |
| `GET/POST /documents/{id}/shared_with {user_id, level: view\|edit}` · `DELETE …/shared_with/{uid}` | share one document with another account on the box |
| `GET /shared` · `GET /documents?shared=1` | what others shared with me (`access`, `owner_name`, `shared_tags` on each) |
| `POST /documents/{id}/reprocess {mode, force_text, language}` | `language` (tesseract codes with +) is saved on the document |
| `GET /ocr/languages` · `POST /ocr/languages {code}` · `DELETE /ocr/languages/{code}` | installed and installable Tesseract packs (admins install) |

## Paperless-ngx compatible API

Paperless clients (Paperless-Mobile, Swift Paperless, scripts) work against `/api/…` with `Authorization: Token <api token>` or `POST /api/token/ {username, password}`: documents (list with the usual filters, `post_document/`, `download/`, `preview/`, `thumb/`, `notes/`, `suggestions/`, `bulk_edit/`), tags, correspondents, document types, storage paths, custom fields, saved views, tasks, statistics, `ui_settings/`, search autocomplete. Everything is the token's person's.

## Labels

`GET/POST /tags`, `PUT/DELETE /tags/{id}` with `{name, color, match, matching_algorithm, is_insensitive, is_inbox}`; the same for `/correspondents`, `/document_types`, `/storage_paths` (`+ path`) and `/custom_fields` (`{name, data_type, extra: {options[], currency}}`). `GET /taxonomy` returns all of them plus saved views in one answer.

Matching algorithms: `0` none, `1` any word, `2` all words, `3` exact phrase, `4` regular expression, `5` fuzzy, `6` auto (learned).

## Views, rules, jobs

| | |
| --- | --- |
| `GET/POST /saved_views`, `PUT/DELETE /saved_views/{id}` | `{name, query: {…list parameters}, on_dashboard, in_sidebar, position}` |
| `GET/POST /rules`, `PUT/DELETE /rules/{id}`, `POST /rules/{id}/run` | `{name, enabled, trigger: added\|updated, filters: {filename, path, source, mime, content, correspondent, document_type, tags[]}, actions: {title, add_tags[], remove_tags[], correspondent, document_type, storage_path, fields{}, favorite}}` |
| `GET /jobs?status=active\|failed&limit=`, `GET /jobs/{id}` (with log), `POST /jobs/{id}/retry`, `POST /jobs/{id}/cancel`, `DELETE /jobs` | |

## Documents folder

| | |
| --- | --- |
| `GET /folder` | `{kind, path, url, user, folder, via_core, password_set, file, inbox, inbox_name, roots, core, core_nextcloud?, core_files?, core_files_error?, core_files_url?, status: {kind, where, last_write, last_inbox, taken, error?, inbox_error?}}` (`core_files`: whether the Documents → Files link works for you) |
| `PUT /folder {kind: none\|folder\|webdav\|nextcloud\|files, path, url, user, password, folder, via_core, file: archive\|original, inbox, inbox_name}` | tests the place, saves, and queues writing every document there |
| `POST /folder/test {…the same}` | `{where, files, folders, inbox_files}` |
| `POST /folder/sync` · `POST /folder/inbox` | write everything again · look into the Inbox now |

## The rest

`GET /dashboard` (Homepage widget: `documents`, `inbox`, `untagged`, `pending`, `failed`, `added_today`, `added_week`, `storage_mb`, …), `GET /statistics`, `GET /changes` (a stamp that moves when anything changes), `GET /trash`, `DELETE /trash`, `GET /export?no_archive=1` (zip), `POST /import` (multipart zip: ours or a Paperless export), `POST /import/paperless {url, token}` and `…/test`, `POST /reindex`, `POST /retrain`, `GET/PUT /settings`, `GET /settings/system`, `GET /users`…, `GET /tokens`…, `GET /backup` (admin), `GET /healthz`, `GET /metrics`.

Pocket Move can copy your documents out and bring documents in (`GET /pocket/portable`, link scopes `move:export` / `move:import`); importing the same zip twice adds nothing.

## For Pocket Search, Pocket Day and Pocket Hub

Three routes answer in the shape every Pocket app uses (Pocket Core, `docs/capabilities.md`). They read only your own documents and change nothing. You can call them with your own session or token; another Pocket app reaches each one only with its own link scope, which opens that route and nothing else (`documents:read` does not open them).

| | | |
| --- | --- | --- |
| `GET /pocket/search?q=&limit=` | `pocket:search` | `{items: [{id, title, snippet, kind: "document", date, url, score}]}`: the search box of the Documents page, best match first; the search syntax below works. `snippet` is the text around the words found, else correspondent · type · how the text starts; `date` is the document's own date |
| `GET /pocket/day/{YYYY-MM-DD}?tz=` | `pocket:day` | `{date, summary, items: [{id, time, title, sub, kind: "added"\|"dated", url}]}`: the documents added that day (with the time they came in) and the ones dated that day; a document that is both shows once, as added. Documents brought over from Paperless or from an export do not count as added. The day follows `tz` when given, else the server's time zone |
| `GET /pocket/widget` | `pocket:widget` | `{line, metrics, items: [{id, title, detail, url}], url}`: what could not be read and what waits in the inbox first, then the latest documents (8 rows at most); `line` like "3 in the inbox", empty when nothing waits; `metrics` Inbox, Untagged, Added this week, Documents |

There is no `POST /pocket/capture`: a document is a file, not a line of text.

## Attach from Pocket and Linked from

Pocket Core's *Attach from Pocket* picker lets another app attach one of your documents by its address (`pocket://documents/document/12`, which opens `/documents/12`); nothing is copied. Core reads two routes with a two-minute pick token (link scope `pocket:attach`, which opens these two and nothing else). They list only your own documents: one another account shared with you is not offered.

| | | |
| --- | --- | --- |
| `GET /pocket/attach?q=&accept=&limit=&cursor=` | `pocket:attach` | `{items: [{id, kind: "document", title, sub, mime, size, date, url, thumb}], next}`: the newest added first, or for `q` the best match first (the search syntax below works). `mime`/`size` are the archived PDF's when there is one, else the original file's; `accept` (`application/pdf,image/*`) keeps only those; pass `next` back as `cursor` for more |
| `GET /pocket/attach/{id}/thumb` | `pocket:attach` | the document's thumbnail (else its first page) as `image/jpeg`, 2 MB at most |
| `GET /pocket/backlinks?kind=document&id=` | (your session) | `{items: [{uri, app, app_name, title, url, …}]}`: what in your other Pocket apps links to the document, shown as *Linked from* under its details |

## Search syntax

`invoice ikea` both words (prefixes match) · `"amount due"` phrase · `-draft` without · `tag:x` `#x` `-tag:x` · `from:x` `type:x` `path:x` (`none` for unset) · `created:2024` `created:2024-05` `created:2023..2024` `created:>2024-01-01` `created:30d` `created:month` · `added:…` · `asn:12` `asn:10..20` · `is:inbox` `is:untagged` `is:favorite` `is:failed` `is:pdf` `is:image` · `has:notes` `has:asn` · `field:name=value` · `title:x`.

## Examples

```sh
# upload with tags and a title
curl -F document=@scan.pdf -F tags=1,2 -F title="Water bill" -H "Authorization: Bearer pd_…" https://documents.example.com/api/v1/documents

# everything from IKEA this year, as JSON
curl -H "Authorization: Bearer pd_…" "https://documents.example.com/api/v1/documents?q=from:ikea+created:year"

# the PDF/A
curl -OJ -H "Authorization: Bearer pd_…" https://documents.example.com/api/v1/documents/12/download
```
