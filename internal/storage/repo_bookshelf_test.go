package storage

import (
	"context"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
)

func TestMissingBookshelfReturnsNotFoundAndPreservesExistingLinks(t *testing.T) {
	ctx := context.Background()
	repo := openTestRepo(t)
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

	shelf, err := repo.CreateBookshelf(ctx, "经典", now)
	if err != nil {
		t.Fatalf("CreateBookshelf: %v", err)
	}
	game := domain.Game{
		ID:           "g-shelf",
		Title:        "Test Game",
		Status:       domain.StatusNotStarted,
		Tags:         []string{},
		BookshelfIDs: []string{shelf.ID},
	}
	if err := repo.UpsertGame(ctx, game); err != nil {
		t.Fatalf("UpsertGame valid shelf: %v", err)
	}

	// Assigning a nonexistent bookshelf ID must return ErrNotFound and roll back, leaving valid link intact.
	if _, err := repo.SetGameBookshelves(ctx, game.ID, []string{"missing-shelf-id"}); err == nil {
		t.Fatal("expected ErrNotFound for nonexistent bookshelf in SetGameBookshelves")
	} else if code, ok := domain.ErrorCodeOf(err); !ok || code != domain.ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	// Sibling case: UpsertGame with nonexistent bookshelf ID also returns ErrNotFound.
	badGame := domain.Game{
		ID:           "g-bad-shelf",
		Title:        "Bad Shelf Game",
		Status:       domain.StatusNotStarted,
		Tags:         []string{},
		BookshelfIDs: []string{"does-not-exist"},
	}
	if err := repo.UpsertGame(ctx, badGame); err == nil {
		t.Fatal("expected ErrNotFound for nonexistent bookshelf in UpsertGame")
	} else if code, ok := domain.ErrorCodeOf(err); !ok || code != domain.ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	// Counterexample: existing valid link remains untouched after rolled-back failures.
	got, err := repo.GetGame(ctx, game.ID)
	if err != nil {
		t.Fatalf("GetGame: %v", err)
	}
	if len(got.BookshelfIDs) != 1 || got.BookshelfIDs[0] != shelf.ID {
		t.Fatalf("expected original bookshelf link preserved, got %+v", got.BookshelfIDs)
	}

	// Rename / Delete nonexistent bookshelf also return ErrNotFound.
	if _, err := repo.RenameBookshelf(ctx, "missing-shelf-id", "新名称"); err == nil {
		t.Fatal("expected ErrNotFound for RenameBookshelf")
	} else if code, ok := domain.ErrorCodeOf(err); !ok || code != domain.ErrNotFound {
		t.Fatalf("expected ErrNotFound for RenameBookshelf, got %v", err)
	}
	if _, err := repo.DeleteBookshelf(ctx, "missing-shelf-id"); err == nil {
		t.Fatal("expected ErrNotFound for DeleteBookshelf")
	} else if code, ok := domain.ErrorCodeOf(err); !ok || code != domain.ErrNotFound {
		t.Fatalf("expected ErrNotFound for DeleteBookshelf, got %v", err)
	}
}
