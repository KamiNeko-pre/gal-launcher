package app

import (
	"gal-launcher-v2/internal/domain"
	"sync"
	"testing"
)

func TestConcurrentMachinePreferenceEditsPreserveOtherFields(t *testing.T) {
	c := newWave2TestContainer(t)
	repo := c.Repo
	for turn := 0; turn < 12; turn++ {
		_, err := repo.SaveMachinePreferences(t.Context(), domain.MachinePreferences{})
		if err != nil {
			t.Fatal(err)
		}
		theme, lang, token := "theme", "language", "example"
		start := make(chan struct{})
		var wg sync.WaitGroup
		errs := make(chan error, 3)
		for _, fn := range []func() error{
			func() error {
				_, e := c.Window.SetMachinePreferences(MachinePreferencesPatch{ThemeID: &theme})
				return e
			},
			func() error {
				_, e := c.Window.SetMachinePreferences(MachinePreferencesPatch{DisplayLanguage: &lang})
				return e
			},
			func() error {
				_, e := c.Window.SetProviderSettings(domain.ProviderSettings{CoverGatewayToken: token})
				return e
			},
		} {
			wg.Add(1)
			go func(work func() error) { defer wg.Done(); <-start; errs <- work() }(fn)
		}
		close(start)
		wg.Wait()
		close(errs)
		for e := range errs {
			if e != nil {
				t.Fatal(e)
			}
		}
		prefs, e := repo.GetMachinePreferences(t.Context())
		if e != nil {
			t.Fatal(e)
		}
		if prefs.ThemeID != theme || prefs.DisplayLanguage != lang || prefs.MetadataProviders.CoverGatewayToken != token {
			t.Fatalf("concurrent updates lost a field on iteration %d: theme=%q language=%q token-present=%v", turn, prefs.ThemeID, prefs.DisplayLanguage, prefs.MetadataProviders.CoverGatewayToken != "")
		}
	}
}

func TestProviderSettingsPatchPreservesAbsentFieldsAndAllowsClearing(t *testing.T) {
	c := newWave2TestContainer(t)
	existing := domain.ProviderSettings{CoverGatewayToken: "test-token", BraveSearchAPIKey: "test-key"}
	if _, err := c.Window.SetProviderSettings(existing); err != nil {
		t.Fatal(err)
	}
	disabled := []string{"steam"}
	updated, err := c.Window.PatchProviderSettings(ProviderSettingsPatch{Disabled: &disabled})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Settings.CoverGatewayToken != configuredSecret || updated.Settings.BraveSearchAPIKey != configuredSecret {
		t.Fatal("the frontend must receive only configured markers for saved credentials")
	}
	prefs, err := c.Repo.GetMachinePreferences(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if prefs.MetadataProviders.CoverGatewayToken != existing.CoverGatewayToken || prefs.MetadataProviders.BraveSearchAPIKey != existing.BraveSearchAPIKey {
		t.Fatal("toggling a source changed an unrelated stored credential")
	}
	clear := ""
	updated, err = c.Window.PatchProviderSettings(ProviderSettingsPatch{CoverGatewayToken: &clear})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Settings.CoverGatewayToken != "" || updated.Settings.BraveSearchAPIKey != configuredSecret || len(updated.Settings.Disabled) != 1 {
		t.Fatal("the frontend must see a cleared credential without exposing the sibling")
	}
	prefs, err = c.Repo.GetMachinePreferences(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if prefs.MetadataProviders.CoverGatewayToken != "" || prefs.MetadataProviders.BraveSearchAPIKey != existing.BraveSearchAPIKey || len(prefs.MetadataProviders.Disabled) != 1 {
		t.Fatal("clearing one field did not preserve the stored siblings")
	}
}
