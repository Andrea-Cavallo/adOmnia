package codestudio

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// Streaming search: the frontend starts a job, receives `search.matches` events while ripgrep is
// still scanning and a final `search.done` (or `search.error`). The synchronous SearchProject
// stays for compatibility and for the replace preview.

// SearchStreamInfo is the handle the UI keeps to cancel the job and to ignore stale events.
type SearchStreamInfo struct {
	ID     string `json:"id"`
	Engine string `json:"engine"`
}

// SearchBatch is one progressive chunk of results.
type SearchBatch struct {
	SearchID     string        `json:"searchId"`
	Matches      []SearchMatch `json:"matches"`
	FilesScanned int           `json:"filesScanned"`
	Truncated    bool          `json:"truncated"`
}

// SearchDone closes a job: the UI stops the spinner even when there were no matches.
type SearchDone struct {
	SearchID     string `json:"searchId"`
	Matches      int    `json:"matches"`
	FilesScanned int    `json:"filesScanned"`
	Truncated    bool   `json:"truncated"`
	ElapsedMs    int64  `json:"elapsedMs"`
	Engine       string `json:"engine"`
}

// SearchFailure is a real error (exit code 2, unreadable root, invalid pattern), not "no matches".
type SearchFailure struct {
	SearchID string `json:"searchId"`
	Message  string `json:"message"`
}

// StartProjectSearch avvia la ricerca in background e restituisce subito l'identificativo del job.
func (s *Service) StartProjectSearch(query SearchQuery) (SearchStreamInfo, error) {
	session, err := s.session(string(query.SessionID))
	if err != nil {
		return SearchStreamInfo{}, err
	}
	matcher, err := compileSearch(query)
	if err != nil {
		return SearchStreamInfo{}, err
	}
	binary, hasRipgrep := RipgrepBinary(s.toolsRoot)
	engine := "go"
	if hasRipgrep {
		engine = "ripgrep"
	}
	id, err := newSearchID()
	if err != nil {
		return SearchStreamInfo{}, err
	}
	ctx, done := s.trackJob(context.Background(), session.ID, id)
	root := session.Project.RealPath
	sessionID := session.ID
	go func() {
		defer done()
		started := time.Now()
		total, scanned, truncated := 0, 0, false
		if hasRipgrep {
			err := s.ripgrepStream(ctx, binary, root, query, streamBatchSize, false, func(matches []SearchMatch, filesScanned int, isTruncated bool) bool {
				if ctx.Err() != nil {
					return false
				}
				total += len(matches)
				if filesScanned > scanned {
					scanned = filesScanned
				}
				truncated = truncated || isTruncated
				s.emit("search.matches", sessionID, id, SearchBatch{SearchID: id, Matches: matches, FilesScanned: scanned, Truncated: truncated})
				return true
			})
			if err != nil {
				if errors.Is(err, context.Canceled) {
					return
				}
				s.emit("search.error", sessionID, id, SearchFailure{SearchID: id, Message: err.Error()})
				return
			}
		} else {
			result, err := s.searchProjectWalk(ctx, session, query, matcher, func(matches []SearchMatch, filesScanned int) {
				if ctx.Err() == nil {
					s.emit("search.matches", sessionID, id, SearchBatch{SearchID: id, Matches: matches, FilesScanned: filesScanned})
				}
			})
			if err != nil {
				if errors.Is(err, context.Canceled) {
					return
				}
				s.emit("search.error", sessionID, id, SearchFailure{SearchID: id, Message: err.Error()})
				return
			}
			total, scanned, truncated = len(result.Matches), result.FilesScanned, result.Truncated
		}
		if ctx.Err() != nil {
			return
		}
		s.emit("search.done", sessionID, id, SearchDone{
			SearchID: id, Matches: total, FilesScanned: scanned, Truncated: truncated,
			ElapsedMs: time.Since(started).Milliseconds(), Engine: engine,
		})
	}()
	return SearchStreamInfo{ID: id, Engine: engine}, nil
}

// trackJob returns a context that also ends when the session closes or adOmnia quits. done ends the job.
func (s *Service) trackJob(ctx context.Context, sessionID SessionID, id string) (tracked context.Context, done func()) {
	tracked, cancel := context.WithCancel(ctx)
	s.searchesMu.Lock()
	defer s.searchesMu.Unlock()
	if s.searches == nil {
		s.searches = map[string]searchJob{}
	}
	s.searches[id] = searchJob{sessionID: sessionID, cancel: cancel}
	return tracked, func() {
		cancel()
		s.searchesMu.Lock()
		defer s.searchesMu.Unlock()
		delete(s.searches, id)
	}
}

// searchJob is a running search, or lint, and the session that owns it.
type searchJob struct {
	sessionID SessionID
	cancel    context.CancelFunc
}

// CancelProjectSearch stops the job if it is still running and belongs to the session.
func (s *Service) CancelProjectSearch(sessionID, id string) {
	s.cancelSearches(func(jobID string, job searchJob) bool {
		return jobID == id && job.sessionID == SessionID(sessionID)
	})
}

// cancelSearches stops the selected jobs: one by id, all those of a closed session, or every job at shutdown.
func (s *Service) cancelSearches(selected func(id string, job searchJob) bool) {
	s.searchesMu.Lock()
	defer s.searchesMu.Unlock()
	for id, job := range s.searches {
		if selected(id, job) {
			job.cancel()
			delete(s.searches, id)
		}
	}
}

func newSearchID() (string, error) {
	var buffer [12]byte
	if _, err := rand.Read(buffer[:]); err != nil {
		return "", fmt.Errorf("search id: %w", err)
	}
	return hex.EncodeToString(buffer[:]), nil
}
