package storage

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"gal-launcher-v2/internal/domain"
)

func TestProviderCredentialsUnreadableDoesNotBlockGeneralPreferences(t *testing.T) {
	origProtect, origUnprotect := protectProvider, unprotectProvider
	t.Cleanup(func() {
		protectProvider, unprotectProvider = origProtect, origUnprotect
	})

	account := "account-A"
	protectProvider = func(plain string) (string, error) {
		return account + ":" + plain, nil
	}
	unprotectProvider = func(cipher string) (string, error) {
		prefix := account + ":"
		if len(cipher) < len(prefix) || cipher[:len(prefix)] != prefix {
			return "", errors.New("dpapi decrypt denied for different Windows user")
		}
		return cipher[len(prefix):], nil
	}

	repo, err := Open(filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.Close() })

	ctx := context.Background()
	_, err = repo.SaveMachinePreferences(ctx, domain.MachinePreferences{
		ThemeID:         "aurora",
		DisplayLanguage: "zh",
		Integration: domain.IntegrationSettings{
			MagpieEnabled: true,
			MagpiePath:    `C:\Tools\Magpie.exe`,
		},
		MetadataProviders: domain.ProviderSettings{
			SteamGridDBAPIKey: "sgdb-secret-123",
			CoverGatewayURL:   "https://gateway.example",
			CoverGatewayToken: "gw-token-456",
		},
	})
	if err != nil {
		t.Fatalf("SaveMachinePreferences on account-A failed: %v", err)
	}

	// Simulate opening library.db under a different Windows user account.
	account = "account-B"

	// 1. General preference reads must succeed with empty secrets while preserving non-secret fields.
	prefs, err := repo.GetMachinePreferences(ctx)
	if err != nil {
		t.Fatalf("GetMachinePreferences should not fail on foreign DPAPI envelope: %v", err)
	}
	if prefs.ThemeID != "aurora" || prefs.Integration.MagpiePath != `C:\Tools\Magpie.exe` {
		t.Fatalf("lost non-secret preferences: %+v", prefs)
	}
	if prefs.MetadataProviders.SteamGridDBAPIKey != "" || prefs.MetadataProviders.CoverGatewayToken != "" {
		t.Fatalf("foreign secrets must not leak: %+v", prefs.MetadataProviders)
	}

	// 2. Non-provider updates (theme / integration) must succeed and preserve the locked envelope verbatim.
	updated, err := repo.UpdateMachinePreferences(ctx, func(p *domain.MachinePreferences) {
		p.ThemeID = "editorial"
		p.Integration.LocaleEmulatorPath = `C:\Tools\LEProc.exe`
	})
	if err != nil {
		t.Fatalf("UpdateMachinePreferences should succeed while provider keys are locked: %v", err)
	}
	if updated.ThemeID != "editorial" || updated.Integration.LocaleEmulatorPath != `C:\Tools\LEProc.exe` {
		t.Fatalf("unexpected updated prefs: %+v", updated)
	}

	// 3. Strict provider reads and provider mutations must still fail closed with kind="provider-unlock".
	if _, err := repo.GetMachinePreferencesStrict(ctx); err == nil {
		t.Fatal("GetMachinePreferencesStrict must fail when DPAPI credentials cannot be decrypted")
	} else {
		var de *domain.DomainError
		if !errors.As(err, &de) || de.Code != domain.ErrPrefsUnreadable || de.Kind != "provider-unlock" {
			t.Fatalf("expected provider-unlock DomainError, got %v", err)
		}
	}
	if _, err := repo.UpdateProviderPreferences(ctx, func(p *domain.MachinePreferences) {
		p.MetadataProviders.Disabled = []string{"steam"}
	}); err == nil {
		t.Fatal("UpdateProviderPreferences must fail closed while credentials are unreadable")
	}

	// 4. Returning to account-A must still decrypt the untouched original credentials alongside the new theme.
	account = "account-A"
	restored, err := repo.GetMachinePreferencesStrict(ctx)
	if err != nil {
		t.Fatalf("returning to account-A should decrypt preserved envelope cleanly: %v", err)
	}
	if restored.ThemeID != "editorial" || restored.Integration.LocaleEmulatorPath != `C:\Tools\LEProc.exe` {
		t.Fatalf("non-provider edits were lost: %+v", restored)
	}
	if restored.MetadataProviders.SteamGridDBAPIKey != "sgdb-secret-123" || restored.MetadataProviders.CoverGatewayToken != "gw-token-456" {
		t.Fatalf("original DPAPI secrets were corrupted or wiped: %+v", restored.MetadataProviders)
	}

	// 5. Explicit reset must refuse on account-A (readable) and succeed on account-B (unreadable).
	if err := repo.ResetUnreadableProviderCredentials(ctx); err == nil {
		t.Fatal("ResetUnreadableProviderCredentials must refuse while credentials are readable")
	}
	account = "account-B"
	if err := repo.ResetUnreadableProviderCredentials(ctx); err != nil {
		t.Fatalf("ResetUnreadableProviderCredentials on account-B failed: %v", err)
	}
	afterReset, err := repo.GetMachinePreferencesStrict(ctx)
	if err != nil {
		t.Fatalf("GetMachinePreferencesStrict should succeed after explicit reset: %v", err)
	}
	if afterReset.ThemeID != "editorial" || afterReset.MetadataProviders.SteamGridDBAPIKey != "" {
		t.Fatalf("unexpected state after credential reset: %+v", afterReset)
	}
}

func TestProviderCredentialsCorruptMixedStateStillFailsClosed(t *testing.T) {
	repo, err := Open(filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.Close() })

	// Corrupt row: has both encrypted envelope AND plaintext secret key simultaneously.
	_, err = repo.DB().Exec(
		`INSERT INTO app_settings (key, value_json) VALUES (?, ?)`,
		settingKeyMachinePrefs,
		`{"themeId":"aurora","providerCredentialsDPAPIV1":"opaque","metadataProviders":{"steamGridDBApiKey":"plain"}}`,
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetMachinePreferences(context.Background()); err == nil {
		t.Fatal("corrupt mixed plaintext+envelope row must still fail closed on GetMachinePreferences")
	}
}
