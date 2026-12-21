package domain

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestDomainErrorWrapAndCode(t *testing.T) {
	cause := errors.New("disk read failed")
	err := WrapError(ErrLibraryCorrupt, "corrupt", "游戏库文件已损坏", `D:\lib\games.json`, cause)
	if code, ok := ErrorCodeOf(err); !ok || code != ErrLibraryCorrupt {
		t.Fatalf("expected code %s, got %s (%v)", ErrLibraryCorrupt, code, ok)
	}
	if !errors.Is(err, cause) {
		t.Fatalf("expected errors.Is to match wrapped cause")
	}
	if code, ok := ErrorCodeOf(errors.New("plain")); ok || code != "" {
		t.Fatalf("expected no DomainError code for plain error, got %s", code)
	}
}

func TestTitleAliasJSONRoundTrip(t *testing.T) {
	raw := `["AliasOne", {"title": "エイリアス", "language": "ja"}]`
	var aliases []TitleAlias
	if err := json.Unmarshal([]byte(raw), &aliases); err != nil {
		t.Fatalf("unmarshal aliases: %v", err)
	}
	if len(aliases) != 2 {
		t.Fatalf("expected 2 aliases, got %d", len(aliases))
	}
	if aliases[0].Title != "AliasOne" || aliases[0].Language != "" {
		t.Fatalf("unexpected first alias: %+v", aliases[0])
	}
	if aliases[1].Title != "エイリアス" || aliases[1].Language != "ja" {
		t.Fatalf("unexpected second alias: %+v", aliases[1])
	}
	encoded, err := json.Marshal(aliases)
	if err != nil {
		t.Fatalf("marshal aliases: %v", err)
	}
	var roundTripped []TitleAlias
	if err := json.Unmarshal(encoded, &roundTripped); err != nil {
		t.Fatalf("roundtrip unmarshal: %v", err)
	}
	if roundTripped[0] != aliases[0] || roundTripped[1] != aliases[1] {
		t.Fatalf("roundtrip mismatch: %+v vs %+v", roundTripped, aliases)
	}
}

func TestApplyPatchRespectsManualFieldsAndTranslationDoesNotWipeBgmScore(t *testing.T) {
	score := 8.7
	count := 1234
	rank := 42
	bgmID := 999
	base := Game{
		ID:                   "g1",
		Title:                "My Custom Title",
		OriginalTitle:        "Original",
		Description:          "Manual desc",
		MetadataManualFields: []string{"title", "description"},
		BgmScore:             &score,
		BgmScoreCount:        &count,
		BgmRank:              &rank,
		BgmID:                &bgmID,
		Rating:               9.0,
		RatingNote:           "剧情收束很稳",
		Status:               StatusInProgress,
	}

	// Rebind metadata should skip locked manual fields (title, description)
	rebindTitle := "Provider Title"
	rebindDesc := "Provider Desc"
	rebindDev := "Key"
	rebound, err := ApplyPatch(base, GamePatch{
		Mode:        PatchModeMetadataRebind,
		Title:       &rebindTitle,
		Description: &rebindDesc,
		Developer:   &rebindDev,
	})
	if err != nil {
		t.Fatalf("apply rebind patch: %v", err)
	}
	if rebound.Title != "My Custom Title" || rebound.Description != "Manual desc" {
		t.Fatalf("manual fields were overwritten: %+v", rebound)
	}
	if rebound.Developer != "Key" {
		t.Fatalf("expected unlocked developer to update, got %q", rebound.Developer)
	}

	// Translation-only patch must NEVER wipe BgmScore/Rating/Title
	zh := "中文简介"
	ts := TranslationSuccess
	hash := "abc123"
	translated, err := ApplyPatch(rebound, GamePatch{
		Mode:                  PatchModeMetadataRetranslate,
		Title:                 &rebindTitle, // ignored in retranslate mode
		DescriptionZh:         &zh,
		TranslationStatus:     &ts,
		DescriptionSourceHash: &hash,
	})
	if err != nil {
		t.Fatalf("apply retranslate patch: %v", err)
	}
	if translated.BgmScore == nil || *translated.BgmScore != 8.7 {
		t.Fatalf("bgmScore was wiped: %v", translated.BgmScore)
	}
	if translated.Rating != 9.0 || translated.RatingNote != "剧情收束很稳" || translated.Title != "My Custom Title" {
		t.Fatalf("unexpected mutation during retranslate: %+v", translated)
	}
	if translated.DescriptionZh != "中文简介" || translated.TranslationStatus != TranslationSuccess {
		t.Fatalf("translation fields not updated: %+v", translated)
	}

	// Manual edit adds newly edited fields to MetadataManualFields (including descriptionZh, titleAliases, localizedTitles)
	newTagList := []string{"ADV"}
	manualZh := "用户手写中文简介"
	manualNote := "通完二周目更惊艳"
	aliases := []TitleAlias{{Title: "手写别名", Language: "zh"}}
	loc := LocalizedTitles{Zh: "手写中文名"}
	manualEdited, err := ApplyPatch(translated, GamePatch{
		Mode:            PatchModeManual,
		Tags:            &newTagList,
		DescriptionZh:   &manualZh,
		RatingNote:      &manualNote,
		TitleAliases:    &aliases,
		LocalizedTitles: &loc,
	})
	if err != nil {
		t.Fatalf("apply manual patch: %v", err)
	}
	if manualEdited.RatingNote != manualNote {
		t.Fatalf("expected ratingNote %q, got %q", manualNote, manualEdited.RatingNote)
	}
	for _, f := range []string{"title", "tags", "descriptionZh", "titleAliases", "localizedTitles"} {
		if !manualEdited.HasManualField(f) {
			t.Fatalf("expected %q in manual fields, got %v", f, manualEdited.MetadataManualFields)
		}
	}
	// Rebind must not overwrite manual descriptionZh, titleAliases, or localizedTitles
	provZh := "外部机翻简介"
	provAliases := []TitleAlias{{Title: "外部别名"}}
	provLoc := LocalizedTitles{Zh: "外部中文名"}
	rebound2, err := ApplyPatch(manualEdited, GamePatch{
		Mode:            PatchModeMetadataRebind,
		DescriptionZh:   &provZh,
		TitleAliases:    &provAliases,
		LocalizedTitles: &provLoc,
	})
	if err != nil {
		t.Fatalf("apply rebind2: %v", err)
	}
	if rebound2.DescriptionZh != manualZh || rebound2.TitleAliases[0].Title != "手写别名" || rebound2.LocalizedTitles.Zh != "手写中文名" {
		t.Fatalf("manual localized fields overwritten by rebind: %+v", rebound2)
	}
}

func TestNormalizeCollectionPreferenceAndProviderSettings(t *testing.T) {
	known := map[string]struct{}{"g1": {}, "g2": {}}
	pref := NormalizeCollectionPreference(CollectionPreference{
		Sort:         "invalid",
		GameOrderIDs: []string{"g2", "stale", "g2", "g1"},
	}, known)
	if pref.Sort != SortLastPlayed || pref.Direction != SortDesc {
		t.Fatalf("unexpected default sort/dir: %+v", pref)
	}
	if len(pref.GameOrderIDs) != 2 || pref.GameOrderIDs[0] != "g2" || pref.GameOrderIDs[1] != "g1" {
		t.Fatalf("unexpected order ids: %v", pref.GameOrderIDs)
	}

	ps := NormalizeProviderSettings(ProviderSettings{
		Disabled: []string{"steam", "unknown", "steam"},
		Priority: map[string]int{"bangumi": 0, "vndb": 1, "unknown": 99},
		CapabilityOff: map[string][]MetadataCapability{
			"bangumi": {CapabilityRating, "bogus"},
		},
	})
	if CanProviderServe(ps, "bangumi", CapabilityRating) {
		t.Fatalf("expected bangumi rating to be disabled")
	}
	if !CanProviderServe(ps, "bangumi", CapabilityBasic) {
		t.Fatalf("expected bangumi basic to remain enabled")
	}
	if CanProviderServe(ps, "steam", CapabilityImage) {
		t.Fatalf("expected disabled steam provider to be blocked")
	}
	active := ActiveProvidersFor(ps, CapabilityBasic)
	if len(active) == 0 || active[0].ID != "bangumi" {
		t.Fatalf("expected bangumi first by priority, got %+v", active)
	}
}

func TestApplyPatchHeroFitAndFocalClamp(t *testing.T) {
	base := Game{ID: "g1", Title: "Test", Status: StatusInProgress}
	coverFit := HeroFitCover
	fx := 125.44
	fy := -12.0
	updated, err := ApplyPatch(base, GamePatch{
		Mode:       PatchModeManual,
		HeroFit:    &coverFit,
		HeroFocalX: &fx,
		HeroFocalY: &fy,
	})
	if err != nil {
		t.Fatalf("ApplyPatch failed: %v", err)
	}
	if updated.HeroFit != HeroFitCover {
		t.Fatalf("expected HeroFit=cover, got %q", updated.HeroFit)
	}
	if updated.HeroFocalX == nil || *updated.HeroFocalX != 100 || updated.HeroFocalY == nil || *updated.HeroFocalY != 0 {
		t.Fatalf("expected clamped focal (100, 0), got (%v, %v)", updated.HeroFocalX, updated.HeroFocalY)
	}

	containFit := HeroFitContain
	reset, err := ApplyPatch(updated, GamePatch{
		Mode:    PatchModeManual,
		HeroFit: &containFit,
	})
	if err != nil {
		t.Fatalf("ApplyPatch contain reset failed: %v", err)
	}
	if reset.HeroFit != "" {
		t.Fatalf("expected contain mode to normalize to empty default, got %q", reset.HeroFit)
	}

	invalidFit := HeroFitMode("stretch")
	if _, err := ApplyPatch(base, GamePatch{HeroFit: &invalidFit}); err == nil {
		t.Fatal("expected invalid HeroFitMode to be rejected")
	}
}
