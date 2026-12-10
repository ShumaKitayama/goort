package tasks

import (
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/ShumaKitayama/goort"
)

const (
	// CodeTaskDuplicate is the declared 409 domain error for duplicate task titles within a tenant.
	CodeTaskDuplicate goort.ErrorCode = "TASK_DUPLICATE"

	// MaxTasksPerTenant bounds the in-memory fixture store.
	MaxTasksPerTenant = 100

	// InitialTaskID exceeds JS Number.MAX_SAFE_INTEGER (9007199254740991) to prove int64 precision (DEV-02d).
	InitialTaskID int64 = 9007199254740993
)

var (
	// ErrStoreFull is returned when a tenant exceeds MaxTasksPerTenant.
	ErrStoreFull = errors.New("fixture store capacity reached")
)

// TaskItem represents a single tenant-scoped task record.
type TaskItem struct {
	ID       int64   `json:"id,string"`
	TenantID string  `json:"tenantId"`
	Title    string  `json:"title"`
	Note     *string `json:"note,omitzero"`
	Done     bool    `json:"done"`
}

// Store is a race-safe, bounded, in-memory fixture store (no persistence promise).
type Store struct {
	mu     sync.RWMutex
	nextID int64
	byTen  map[string][]TaskItem
}

// NewStore initializes a fixture store with deterministic seed data per tenant.
func NewStore() *Store {
	seedNote := "Seeded with int64 > Number.MAX_SAFE_INTEGER"
	return &Store{
		nextID: InitialTaskID + 2,
		byTen: map[string][]TaskItem{
			"tenant-alpha": {
				{
					ID:       InitialTaskID,
					TenantID: "tenant-alpha",
					Title:    "Verify contract snapshot",
					Note:     &seedNote,
					Done:     false,
				},
			},
			"tenant-beta": {
				{
					ID:       InitialTaskID + 1,
					TenantID: "tenant-beta",
					Title:    "Isolated beta task",
					Note:     nil,
					Done:     true,
				},
			},
		},
	}
}

// List returns a snapshot slice of tasks for tenantID.
func (s *Store) List(tenantID string) []TaskItem {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := s.byTen[tenantID]
	out := make([]TaskItem, len(items))
	for i, it := range items {
		if it.Note != nil {
			cp := *it.Note
			it.Note = &cp
		}
		out[i] = it
	}
	return out
}

// Create adds a task for tenantID, returning goort.Fail(CodeTaskDuplicate) on duplicate title.
func (s *Store) Create(tenantID, title string, note *string) (TaskItem, error) {
	trimmed := strings.TrimSpace(title)
	s.mu.Lock()
	defer s.mu.Unlock()

	existing := s.byTen[tenantID]
	if len(existing) >= MaxTasksPerTenant {
		return TaskItem{}, ErrStoreFull
	}
	if slices.ContainsFunc(existing, func(it TaskItem) bool {
		return strings.EqualFold(it.Title, trimmed)
	}) {
		return TaskItem{}, goort.Fail(CodeTaskDuplicate)
	}

	id := s.nextID
	s.nextID++
	var noteCopy *string
	if note != nil {
		v := *note
		noteCopy = &v
	}
	item := TaskItem{
		ID:       id,
		TenantID: tenantID,
		Title:    trimmed,
		Note:     noteCopy,
		Done:     false,
	}
	s.byTen[tenantID] = append(existing, item)
	return item, nil
}
