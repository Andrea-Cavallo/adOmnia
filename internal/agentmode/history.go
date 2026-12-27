package agentmode

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
	bolt "go.etcd.io/bbolt"
)

const (
	agentChatsBucket        = "agentchats"
	threadMetaPrefix        = "meta:"
	turnKeyPrefix           = "turn:"
	defaultThreadRetention  = 90 * 24 * time.Hour
	defaultMaxActiveThreads = 200
)

var (
	// ErrThreadNotFound also covers a thread outside the caller's scope.
	ErrThreadNotFound = errors.New("agent thread not found")
	// ErrThreadExists prevents a new thread from overwriting saved history.
	ErrThreadExists = errors.New("agent thread already exists")
	// ErrThreadArchived rejects changes until a later archive slice restores the thread.
	ErrThreadArchived = errors.New("agent thread is archived")
	// ErrTurnExists prevents duplicate turn IDs from forking saved history.
	ErrTurnExists = errors.New("agent turn already exists")
)

// History persists agent threads in the existing agentchats bucket.
// Its zero value uses production retention and the storage lifecycle owned by internal/storage.
type History struct {
	now              func() time.Time
	retention        time.Duration
	maxActiveThreads int
}

// StartThread creates an active thread with zero usage and History-assigned timestamps.
func (h *History) StartThread(thread Thread) (Thread, error) {
	now := h.currentTime()
	thread, err := prepareThread(thread, now)
	if err != nil {
		return Thread{}, err
	}
	encoded, err := jsonutil.Marshal(thread)
	if err != nil {
		return Thread{}, fmt.Errorf("encode thread: %w", err)
	}
	database, err := currentDatabase()
	if err != nil {
		return Thread{}, err
	}
	err = database.Update(func(tx *bolt.Tx) error {
		bucket, err := agentBucket(tx)
		if err != nil {
			return err
		}
		if bucket.Get(threadMetaKey(thread.ID)) != nil {
			return fmt.Errorf("%w: %s", ErrThreadExists, thread.ID)
		}
		if err := bucket.Put(threadMetaKey(thread.ID), encoded); err != nil {
			return err
		}
		return h.pruneAfterWrite(bucket, now, thread.ID)
	})
	if err != nil {
		return Thread{}, fmt.Errorf("start thread: %w", err)
	}
	return thread, nil
}

// Thread loads metadata only when both workspace scope values match.
func (h *History) Thread(ref ThreadRef) (Thread, error) {
	ref, err := prepareRef(ref)
	if err != nil {
		return Thread{}, err
	}
	database, err := currentDatabase()
	if err != nil {
		return Thread{}, err
	}
	var thread Thread
	err = database.View(func(tx *bolt.Tx) error {
		bucket, err := agentBucket(tx)
		if err != nil {
			return err
		}
		thread, err = readThreadRecord(bucket, ref.ThreadID)
		if err != nil {
			return err
		}
		return requireThreadScope(thread, ref)
	})
	if err != nil {
		return Thread{}, fmt.Errorf("load thread: %w", err)
	}
	return thread, nil
}

// Threads lists newest-first summaries and prunes expired or excess active threads atomically.
func (h *History) Threads(scope ThreadScope) ([]ThreadSummary, error) {
	scope, err := prepareScope(scope)
	if err != nil {
		return nil, err
	}
	now := h.currentTime()
	database, err := currentDatabase()
	if err != nil {
		return nil, err
	}
	summaries := []ThreadSummary{}
	err = database.Update(func(tx *bolt.Tx) error {
		bucket, err := agentBucket(tx)
		if err != nil {
			return err
		}
		threads, err := readThreadRecords(bucket)
		if err != nil {
			return err
		}
		kept, err := h.pruneThreads(bucket, threads, now, "")
		if err != nil {
			return err
		}
		for _, thread := range kept {
			if !sameScope(thread, scope) {
				continue
			}
			summaries = append(summaries, ThreadSummary{
				ID: thread.ID, WorkspaceID: thread.WorkspaceID, Driver: thread.Driver, Title: thread.Title,
				CreatedAt: thread.CreatedAt, UpdatedAt: thread.UpdatedAt, ArchivedAt: thread.ArchivedAt,
			})
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list threads: %w", err)
	}
	return summaries, nil
}

// RenameThread normalizes a non-empty title without changing activity order or archived threads.
func (h *History) RenameThread(ref ThreadRef, title string) (Thread, error) {
	ref, err := prepareRef(ref)
	if err != nil {
		return Thread{}, err
	}
	title, err = prepareTitle(title, true)
	if err != nil {
		return Thread{}, err
	}
	now := h.currentTime()
	database, err := currentDatabase()
	if err != nil {
		return Thread{}, err
	}
	var thread Thread
	err = database.Update(func(tx *bolt.Tx) error {
		bucket, err := agentBucket(tx)
		if err != nil {
			return err
		}
		thread, err = readThreadRecord(bucket, ref.ThreadID)
		if err != nil {
			return err
		}
		if err := requireThreadScope(thread, ref); err != nil {
			return err
		}
		if thread.ArchivedAt != 0 {
			return fmt.Errorf("%w: %s", ErrThreadArchived, ref.ThreadID)
		}
		thread.Title = title
		encoded, err := jsonutil.Marshal(thread)
		if err != nil {
			return fmt.Errorf("encode thread: %w", err)
		}
		if err := bucket.Put(threadMetaKey(thread.ID), encoded); err != nil {
			return err
		}
		return h.pruneAfterWrite(bucket, now, thread.ID)
	})
	if err != nil {
		return Thread{}, fmt.Errorf("rename thread: %w", err)
	}
	return thread, nil
}

// RemoveThread deletes metadata and every turn in one transaction after checking scope.
func (h *History) RemoveThread(ref ThreadRef) error {
	ref, err := prepareRef(ref)
	if err != nil {
		return err
	}
	database, err := currentDatabase()
	if err != nil {
		return err
	}
	err = database.Update(func(tx *bolt.Tx) error {
		bucket, err := agentBucket(tx)
		if err != nil {
			return err
		}
		thread, err := readThreadRecord(bucket, ref.ThreadID)
		if err != nil {
			return err
		}
		if err := requireThreadScope(thread, ref); err != nil {
			return err
		}
		return deleteThreadRecord(bucket, thread.ID)
	})
	if err != nil {
		return fmt.Errorf("remove thread: %w", err)
	}
	return nil
}

// RecordTurn appends completed work and updates aggregate usage in the same transaction.
// Budget checks belong to the future turn runtime so executed history is never discarded.
func (h *History) RecordTurn(ref ThreadRef, turn Turn) (Thread, error) {
	ref, err := prepareRef(ref)
	if err != nil {
		return Thread{}, err
	}
	now := h.currentTime()
	turn, err = prepareTurn(ref.ThreadID, turn, now)
	if err != nil {
		return Thread{}, err
	}
	encodedTurn, err := jsonutil.Marshal(turn)
	if err != nil {
		return Thread{}, fmt.Errorf("encode turn: %w", err)
	}
	database, err := currentDatabase()
	if err != nil {
		return Thread{}, err
	}
	var thread Thread
	err = database.Update(func(tx *bolt.Tx) error {
		bucket, err := agentBucket(tx)
		if err != nil {
			return err
		}
		thread, err = readThreadRecord(bucket, ref.ThreadID)
		if err != nil {
			return err
		}
		if err := requireThreadScope(thread, ref); err != nil {
			return err
		}
		if thread.ArchivedAt != 0 {
			return fmt.Errorf("%w: %s", ErrThreadArchived, ref.ThreadID)
		}
		if bucket.Get(turnKey(ref.ThreadID, turn.ID)) != nil {
			return fmt.Errorf("%w: %s", ErrTurnExists, turn.ID)
		}
		thread.Usage, err = addUsage(thread.Usage, turn.Usage)
		if err != nil {
			return err
		}
		thread.RequestsSent, err = addRequestCounts(thread.RequestsSent, turn.RequestsSent)
		if err != nil {
			return err
		}
		thread.UpdatedAt = now.UnixMilli()
		encodedThread, err := jsonutil.Marshal(thread)
		if err != nil {
			return fmt.Errorf("encode thread: %w", err)
		}
		if err := bucket.Put(turnKey(ref.ThreadID, turn.ID), encodedTurn); err != nil {
			return err
		}
		if err := bucket.Put(threadMetaKey(thread.ID), encodedThread); err != nil {
			return err
		}
		return h.pruneAfterWrite(bucket, now, thread.ID)
	})
	if err != nil {
		return Thread{}, fmt.Errorf("record turn: %w", err)
	}
	return thread, nil
}

// Turns loads a scope-checked thread's turns in chronological order with ID tie-breaking.
func (h *History) Turns(ref ThreadRef) ([]Turn, error) {
	ref, err := prepareRef(ref)
	if err != nil {
		return nil, err
	}
	database, err := currentDatabase()
	if err != nil {
		return nil, err
	}
	turns := []Turn{}
	err = database.View(func(tx *bolt.Tx) error {
		bucket, err := agentBucket(tx)
		if err != nil {
			return err
		}
		thread, err := readThreadRecord(bucket, ref.ThreadID)
		if err != nil {
			return err
		}
		if err := requireThreadScope(thread, ref); err != nil {
			return err
		}
		prefix := turnPrefix(ref.ThreadID)
		cursor := bucket.Cursor()
		for key, value := cursor.Seek([]byte(prefix)); key != nil && bytes.HasPrefix(key, []byte(prefix)); key, value = cursor.Next() {
			turnID := strings.TrimPrefix(string(key), prefix)
			turn, err := decodeTurn(value, ref.ThreadID, turnID)
			if err != nil {
				return err
			}
			turns = append(turns, turn)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("load turns: %w", err)
	}
	sort.Slice(turns, func(i, j int) bool {
		if turns[i].CreatedAt == turns[j].CreatedAt {
			return turns[i].ID < turns[j].ID
		}
		return turns[i].CreatedAt < turns[j].CreatedAt
	})
	return turns, nil
}

func (h *History) currentTime() time.Time {
	if h != nil && h.now != nil {
		return h.now()
	}
	return time.Now()
}

func (h *History) retentionWindow() time.Duration {
	if h != nil && h.retention > 0 {
		return h.retention
	}
	return defaultThreadRetention
}

func (h *History) activeThreadLimit() int {
	if h != nil && h.maxActiveThreads > 0 {
		return h.maxActiveThreads
	}
	return defaultMaxActiveThreads
}

func currentDatabase() (*bolt.DB, error) {
	database := storage.DB()
	if database == nil {
		return nil, errors.New("storage not initialized")
	}
	return database, nil
}

func agentBucket(tx *bolt.Tx) (*bolt.Bucket, error) {
	bucket := tx.Bucket([]byte(agentChatsBucket))
	if bucket == nil {
		return nil, errors.New("agentchats bucket not found")
	}
	return bucket, nil
}

func readThreadRecord(bucket *bolt.Bucket, id string) (Thread, error) {
	encoded := bucket.Get(threadMetaKey(id))
	if encoded == nil {
		return Thread{}, fmt.Errorf("%w: %s", ErrThreadNotFound, id)
	}
	return decodeThread(encoded, id)
}

func readThreadRecords(bucket *bolt.Bucket) ([]Thread, error) {
	threads := []Thread{}
	prefix := []byte(threadMetaPrefix)
	cursor := bucket.Cursor()
	for key, value := cursor.Seek(prefix); key != nil && bytes.HasPrefix(key, prefix); key, value = cursor.Next() {
		id := strings.TrimPrefix(string(key), threadMetaPrefix)
		thread, err := decodeThread(value, id)
		if err != nil {
			return nil, err
		}
		threads = append(threads, thread)
	}
	return threads, nil
}

func requireThreadScope(thread Thread, ref ThreadRef) error {
	if !sameScope(thread, ThreadScope{Workspace: ref.Workspace, WorkspaceID: ref.WorkspaceID}) {
		return fmt.Errorf("%w: %s", ErrThreadNotFound, ref.ThreadID)
	}
	return nil
}

func sameScope(thread Thread, scope ThreadScope) bool {
	return thread.Workspace == scope.Workspace && thread.WorkspaceID == scope.WorkspaceID
}

func deleteThreadRecord(bucket *bolt.Bucket, id string) error {
	if err := bucket.Delete(threadMetaKey(id)); err != nil {
		return err
	}
	prefix := []byte(turnPrefix(id))
	cursor := bucket.Cursor()
	for key, _ := cursor.Seek(prefix); key != nil && bytes.HasPrefix(key, prefix); key, _ = cursor.Next() {
		if err := cursor.Delete(); err != nil {
			return err
		}
	}
	return nil
}

func (h *History) pruneAfterWrite(bucket *bolt.Bucket, now time.Time, protectID string) error {
	threads, err := readThreadRecords(bucket)
	if err != nil {
		return err
	}
	_, err = h.pruneThreads(bucket, threads, now, protectID)
	return err
}

func (h *History) pruneThreads(bucket *bolt.Bucket, threads []Thread, now time.Time, protectID string) ([]Thread, error) {
	sort.Slice(threads, func(i, j int) bool {
		if threads[i].UpdatedAt == threads[j].UpdatedAt {
			return threads[i].ID < threads[j].ID
		}
		return threads[i].UpdatedAt > threads[j].UpdatedAt
	})
	keep := make([]bool, len(threads))
	active := 0
	for index, thread := range threads {
		if thread.ArchivedAt != 0 {
			keep[index] = true
			continue
		}
		if thread.ID == protectID {
			keep[index] = true
			active++
		}
	}
	cutoff := now.Add(-h.retentionWindow()).UnixMilli()
	limit := h.activeThreadLimit()
	removed := []string{}
	for index, thread := range threads {
		if keep[index] || thread.ArchivedAt != 0 {
			continue
		}
		if thread.UpdatedAt >= cutoff && active < limit {
			keep[index] = true
			active++
			continue
		}
		removed = append(removed, thread.ID)
	}
	for _, id := range removed {
		if err := deleteThreadRecord(bucket, id); err != nil {
			return nil, err
		}
	}
	kept := make([]Thread, 0, len(threads)-len(removed))
	for index, thread := range threads {
		if keep[index] {
			kept = append(kept, thread)
		}
	}
	return kept, nil
}

func addRequestCounts(left, right int) (int, error) {
	if left < 0 || right < 0 {
		return 0, errors.New("sent-request counts must not be negative")
	}
	if left > math.MaxInt-right {
		return 0, errors.New("sent-request count overflow")
	}
	return left + right, nil
}
