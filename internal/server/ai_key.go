package server

import (
	"context"
	"strings"
	"sync"
	"time"

	core "github.com/abjelosevic88/pocket-homelab-core/sdk"
)

// ---- automatic AI runs on an API key ----
//
// What the app does by itself (a new document filed after OCR, the queue of
// waiting, failed and older documents) goes to Pocket AI marked as
// background. Pocket AI runs background work only on the person's API key
// (Anthropic, OpenAI or Google): a Claude sign-in is for what its owner does
// by hand, not for an app working on its own. Without a key the documents
// wait, their tries are not used up, and Settings says where to add one.
// "Fill in with AI" on a document is a click and works either way. A personal
// OpenAI key set in this app is an API key already.

// aiKeyMessage is what a waiting document and Settings say.
const aiKeyMessage = "Filling in documents automatically needs an API key (Anthropic, OpenAI or Google) in Pocket AI"

// aiKeyWait is how long a document waits before the key is looked for again.
const aiKeyWait = 15 * time.Minute

// pocketAITooOldMessage: the background mark is understood from Pocket AI
// 0.155.0. An older one turns the unknown field down with its generic "at
// most 300,000 bytes" answer, so the document says what is really wrong.
const pocketAITooOldMessage = "Filling in documents automatically needs Pocket AI 0.155.0 or newer. Update Pocket AI (Pocket Core → Apps → Pocket AI); Fill in with AI on the document works with any version."

func pocketAITooOld(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "HTTP 400") && (strings.Contains(msg, "300,000 bytes") || strings.Contains(msg, `unknown field "background"`))
}

type aiKeyState struct {
	uses     bool // the person's AI is Pocket AI (not their own OpenAI key)
	apiKey   bool // Pocket AI has an API key of theirs (or could not tell)
	setupURL string
	at       time.Time
}

// missing: automatic work would be refused.
func (k aiKeyState) missing() bool { return k.uses && !k.apiKey }

const aiKeyStateTTL = 3 * time.Minute

type aiKeyCache struct {
	mu sync.Mutex
	m  map[int64]aiKeyState
}

func (c *aiKeyCache) get(uid int64) (aiKeyState, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	st, ok := c.m[uid]
	ttl := aiKeyStateTTL
	if st.missing() {
		ttl = 20 * time.Second // a key just added shows soon
	}
	return st, ok && time.Since(st.at) < ttl
}

func (c *aiKeyCache) forget(uid int64) {
	c.mu.Lock()
	delete(c.m, uid)
	c.mu.Unlock()
}

func (c *aiKeyCache) set(uid int64, st aiKeyState) {
	c.mu.Lock()
	if c.m == nil {
		c.m = map[int64]aiKeyState{}
	}
	c.m[uid] = st
	c.mu.Unlock()
}

// aiKeyStatus asks Pocket AI (its models list, remembered a few minutes)
// whether the person's automatic work can run there. Not using Pocket AI,
// Pocket AI not answering, or one too old to say (no setup address) all
// count as "nothing to tell": the request itself then decides.
func (s *Server) aiKeyStatus(ctx context.Context, uid int64) aiKeyState {
	if st, ok := s.aiKeys.get(uid); ok {
		return st
	}
	st := aiKeyState{apiKey: true, at: time.Now()}
	settings, _ := s.store.GetSettings(ctx, uid)
	pocket, status := s.inferenceFor(ctx, uid, settings.AIProvider, settings.AIKey != "")
	if pocket != nil && status.Ready {
		st.uses = true
		mctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		models, err := pocket.Models(mctx)
		cancel()
		if err == nil && models.SetupURL != "" {
			st.apiKey, st.setupURL = models.APIKey, models.SetupURL
		}
	}
	s.aiKeys.set(uid, st)
	return st
}

// aiKeyRefused says whether err is Pocket AI asking for an API key, and
// remembers it so the next documents wait without asking again.
func (s *Server) aiKeyRefused(uid int64, err error) (string, bool) {
	e, ok := core.IsAPIKeyRequired(err)
	if !ok {
		return "", false
	}
	s.aiKeys.set(uid, aiKeyState{uses: true, apiKey: false, setupURL: e.SetupURL, at: time.Now()})
	return aiKeyMessage, true
}
