// Package tasks provides the starter in-memory task store and HTTP handlers.
package tasks

import (
	"slices"
	"sync"
)

// TaskItem represents a single tenant-scoped task summary.
type TaskItem struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// Store is a race-safe in-memory task store with deterministic two-tenant seed data.
type Store struct {
	mu    sync.RWMutex
	byTen map[string][]TaskItem
}

// NewStore initializes the in-memory fixture store for tenant-alpha and tenant-beta.
func NewStore() *Store {
	return &Store{
		byTen: map[string][]TaskItem{
			"tenant-alpha": {
				{ID: "task-alpha-1", Title: "Verify baseline task list"},
				{ID: "task-alpha-2", Title: "Review tenant isolation checks"},
			},
			"tenant-beta": {
				{ID: "task-beta-1", Title: "Verify beta tenant isolation"},
			},
		},
	}
}

// List returns a snapshot copy of tasks for tenantID.
func (s *Store) List(tenantID string) []TaskItem {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := s.byTen[tenantID]
	if len(items) == 0 {
		return []TaskItem{}
	}
	return slices.Clone(items)
}
