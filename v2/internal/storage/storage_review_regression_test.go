package storage

import (
	"encoding/json"
	"gal-launcher-v2/internal/domain"
	"reflect"
	"testing"
)

func TestStorageReviewWishlistRoundTrip(t *testing.T) {
	pref := domain.CollectionPreference{Sort: domain.SortManual, Direction: domain.SortDirection("desc"), GameOrderIDs: []string{"b", "a", "installed"}}
	raw, err := json.Marshal(domain.LibraryDocument{Version: 1, Games: []domain.Game{{ID: "a", Status: domain.StatusWantToPlay}, {ID: "b", Status: domain.StatusWantToPlay}, {ID: "installed", Status: domain.StatusWantToPlay, ExecutablePath: "game.exe"}}, CollectionPreferences: map[string]domain.CollectionPreference{"wishlist": pref}})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := parseAndValidateLibraryJSON(raw, "fixture.json")
	if err != nil {
		t.Fatal(err)
	}
	got := doc.CollectionPreferences["wishlist"]
	if got.Sort != pref.Sort || got.Direction != pref.Direction || !reflect.DeepEqual(got.GameOrderIDs, []string{"b", "a"}) {
		t.Fatalf("lost wishlist sort/order: %+v", got)
	}
}
