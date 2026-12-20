package launcher

import (
	"io/fs"
	"os"
	"testing"

	"gal-launcher-v2/internal/domain"
)

type neverExistsFS struct{}

func (neverExistsFS) Stat(string) (fs.FileInfo, error) { return nil, os.ErrNotExist }
func (neverExistsFS) ReadDir(string) ([]fs.DirEntry, error) {
	return nil, os.ErrNotExist
}
func (neverExistsFS) Open(string) (*os.File, error) { return nil, os.ErrNotExist }

func TestSteamLaunchURLValidationStatusAndPlan(t *testing.T) {
	validGame := domain.Game{
		ID:             "steam-valid",
		Title:          "ATRI",
		ExecutablePath: "steam://rungameid/1144400",
		Status:         domain.StatusNotStarted,
	}
	if status := DeriveInstallationStatus(validGame, StatusDependencies{FS: neverExistsFS{}}); status != "available" {
		t.Fatalf("expected valid steam://rungameid/1144400 status=available without os.Stat, got %q", status)
	}
	plan, err := BuildLaunchPlan(validGame, nil)
	if err != nil {
		t.Fatalf("BuildLaunchPlan failed for valid steam URL: %v", err)
	}
	if plan.ExecutablePath != "steam://rungameid/1144400" {
		t.Fatalf("unexpected plan.ExecutablePath: %q", plan.ExecutablePath)
	}

	for _, bad := range []string{
		"steam://malicious",
		"steam://open/main",
		"steam://rungameid/",
		"steam://rungameid/123abc",
		"steam://rungameid/1144400/extra",
		"steam://rungameid/1144400 --flag",
	} {
		if IsValidSteamLaunchURL(bad) {
			t.Fatalf("expected %q to be rejected by IsValidSteamLaunchURL", bad)
		}
		badGame := domain.Game{
			ID:             "steam-bad",
			ExecutablePath: bad,
			Status:         domain.StatusNotStarted,
		}
		if status := DeriveInstallationStatus(badGame, StatusDependencies{FS: neverExistsFS{}}); status == "available" {
			t.Fatalf("expected %q not to report available", bad)
		}
		if _, err := BuildLaunchPlan(badGame, nil); err == nil {
			t.Fatalf("expected BuildLaunchPlan to reject %q", bad)
		}
	}
}
