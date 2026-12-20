package metadata

import (
	"context"
	"sync"

	"gal-launcher-v2/internal/domain"
)

// QueueStore abstracts persistent storage for background metadata queue tasks
// and atomic per-game patching.
type QueueStore interface {
	LoadQueue(ctx context.Context) ([]domain.MetadataQueueTask, bool, error)
	SaveTask(ctx context.Context, task domain.MetadataQueueTask) error
	SetQueueCancelled(ctx context.Context, cancelled bool) error
	GetGame(ctx context.Context, gameID string) (domain.Game, error)
	PatchGame(ctx context.Context, gameID string, patch domain.GamePatch) (domain.Game, error)
}

// MemoryQueueStore is an atomic, thread-safe in-memory QueueStore for tests
// and standalone usage.
type MemoryQueueStore struct {
	mu        sync.Mutex
	tasks     map[string]domain.MetadataQueueTask
	order     []string
	cancelled bool
	games     map[string]domain.Game
}

// NewMemoryQueueStore creates a MemoryQueueStore seeded with games.
func NewMemoryQueueStore(games ...domain.Game) *MemoryQueueStore {
	gm := make(map[string]domain.Game, len(games))
	for _, g := range games {
		gm[g.ID] = g
	}
	return &MemoryQueueStore{
		tasks: make(map[string]domain.MetadataQueueTask),
		games: gm,
	}
}

func (s *MemoryQueueStore) SeedTask(task domain.MetadataQueueTask) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.tasks[task.ID]; !ok {
		s.order = append(s.order, task.ID)
	}
	s.tasks[task.ID] = task
}

func (s *MemoryQueueStore) LoadQueue(_ context.Context) ([]domain.MetadataQueueTask, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]domain.MetadataQueueTask, 0, len(s.order))
	for _, id := range s.order {
		if t, ok := s.tasks[id]; ok {
			out = append(out, t)
		}
	}
	return out, s.cancelled, nil
}

func (s *MemoryQueueStore) SaveTask(_ context.Context, task domain.MetadataQueueTask) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.tasks[task.ID]; !ok {
		s.order = append(s.order, task.ID)
	}
	s.tasks[task.ID] = task
	return nil
}

func (s *MemoryQueueStore) SetQueueCancelled(_ context.Context, cancelled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancelled = cancelled
	return nil
}

func (s *MemoryQueueStore) GetGame(_ context.Context, gameID string) (domain.Game, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, ok := s.games[gameID]
	if !ok {
		return domain.Game{}, domain.NewError(domain.ErrNotFound, "game not found: "+gameID)
	}
	return g, nil
}

func (s *MemoryQueueStore) PatchGame(_ context.Context, gameID string, patch domain.GamePatch) (domain.Game, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, ok := s.games[gameID]
	if !ok {
		return domain.Game{}, domain.NewError(domain.ErrNotFound, "game not found: "+gameID)
	}
	next, err := domain.ApplyPatch(g, patch)
	if err != nil {
		return g, err
	}
	s.games[gameID] = next
	return next, nil
}
