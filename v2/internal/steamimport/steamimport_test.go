package steamimport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gal-launcher-v2/internal/netclient"
)

func TestScanLocalSteamVDFAndACF(t *testing.T) {
	tmp := t.TempDir()
	steamRoot := filepath.Join(tmp, "Steam")
	secondLib := filepath.Join(tmp, "D_SteamLibrary")

	if err := os.MkdirAll(filepath.Join(steamRoot, "steamapps", "common", "ATRI"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(secondLib, "steamapps", "common", "CLANNAD"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(steamRoot, "userdata", "12345678", "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(steamRoot, "steamapps", "common", "ATRI", "ATRI.exe"), []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(secondLib, "steamapps", "common", "CLANNAD", "SiglusEngine.exe"), []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}

	libVDF := `"libraryfolders"
{
	"0"
	{
		"path"		"` + strings.ReplaceAll(steamRoot, `\`, `\\`) + `"
	}
	"1"
	{
		"path"		"` + strings.ReplaceAll(secondLib, `\`, `\\`) + `"
	}
}`
	if err := os.WriteFile(filepath.Join(steamRoot, "steamapps", "libraryfolders.vdf"), []byte(libVDF), 0o644); err != nil {
		t.Fatal(err)
	}

	acf1 := `"AppState"
{
	"appid"		"1230140"
	"name"		"ATRI -My Dear Moments-"
	"installdir"	"ATRI"
}`
	acf2 := `"AppState"
{
	"appid"		"324160"
	"name"		"CLANNAD"
	"installdir"	"CLANNAD"
}`
	acfRedist := `"AppState"
{
	"appid"		"228980"
	"name"		"Steamworks Common Redistributables"
	"installdir"	"Steamworks Shared"
}`
	_ = os.WriteFile(filepath.Join(steamRoot, "steamapps", "appmanifest_1230140.acf"), []byte(acf1), 0o644)
	_ = os.WriteFile(filepath.Join(secondLib, "steamapps", "appmanifest_324160.acf"), []byte(acf2), 0o644)
	_ = os.WriteFile(filepath.Join(steamRoot, "steamapps", "appmanifest_228980.acf"), []byte(acfRedist), 0o644)

	// Case-insensitive "apps" lowercase!
	localConfig := `"UserLocalConfigStore"
{
	"Software"
	{
		"Valve"
		{
			"Steam"
			{
				"apps"
				{
					"1230140"
					{
						"LastPlayed"	"1730000000"
						"Playtime"		"185"
					}
					"324160"
					{
						"LastPlayed"	"1720000000"
						"Playtime"		"600"
					}
				}
			}
		}
	}
}`
	_ = os.WriteFile(filepath.Join(steamRoot, "userdata", "12345678", "config", "localconfig.vdf"), []byte(localConfig), 0o644)

	res, err := ScanLocalSteam(steamRoot)
	if err != nil {
		t.Fatalf("ScanLocalSteam failed: %v", err)
	}
	if len(res.Games) != 2 {
		t.Fatalf("expected 2 games (excluding redist 228980), got %d: %+v", len(res.Games), res.Games)
	}
	// Sorted by playtime desc -> CLANNAD (600m) first, ATRI (185m) second.
	if res.Games[0].AppID != 324160 || res.Games[0].PlaytimeSeconds != 36000 {
		t.Fatalf("unexpected first game: %+v", res.Games[0])
	}
	if res.Games[1].AppID != 1230140 || res.Games[1].PlaytimeSeconds != 185*60 || !strings.HasSuffix(res.Games[1].ExecutablePath, "ATRI.exe") {
		t.Fatalf("unexpected second game: %+v", res.Games[1])
	}
}

func TestFetchOwnedGamesMockAPI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/IPlayerService/GetOwnedGames/v0001/" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.URL.Query().Get("key") != "my-api-key" || r.URL.Query().Get("steamid") != "76561198000000000" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"response": {
				"game_count": 2,
				"games": [
					{"appid": 412830, "name": "STEINS;GATE", "playtime_forever": 1420, "img_icon_url": "abc123", "rtime_last_played": 1730000000},
					{"appid": 228980, "name": "Steamworks Common Redistributables", "playtime_forever": 0}
				]
			}
		}`))
	}))
	defer srv.Close()

	cli := netclient.NewClient(netclient.Config{Version: "test"})
	res, err := FetchOwnedGames(context.Background(), cli, srv.URL, "76561198000000000", "my-api-key")
	if err != nil {
		t.Fatalf("FetchOwnedGames failed: %v", err)
	}
	if len(res.Games) != 1 || res.Games[0].AppID != 412830 || res.Games[0].PlaytimeSeconds != 1420*60 {
		t.Fatalf("unexpected webapi result: %+v", res)
	}
}

func TestLooksLikeVisualNovelAvoidsFalsePositives(t *testing.T) {
	if looksLikeVisualNovel("The Matrix Awakens", nil) {
		t.Fatalf("expected The Matrix Awakens not to be misclassified as visual novel")
	}
	if looksLikeVisualNovel("ATRI -My Dear Moments-", nil) {
		t.Fatalf("expected no hardcoded title whitelist match for ATRI without tags")
	}
	if !looksLikeVisualNovel("Sample Visual Novel", nil) {
		t.Fatalf("expected explicit Visual Novel genre phrase to match")
	}
	if !looksLikeVisualNovel("My Galgame Edition", nil) {
		t.Fatalf("expected explicit Galgame token to match")
	}
	if !looksLikeVisualNovel("Any Title", []string{"Visual Novel"}) {
		t.Fatalf("expected Visual Novel tag to match")
	}
}

func TestFetchOwnedGamesRedactsAPIKeyOnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	closedURL := srv.URL
	srv.Close()

	cli := netclient.NewClient(netclient.Config{Version: "test"})
	secretKey := "STEAM_SECRET_KEY_XYZ_98765"
	_, err := FetchOwnedGames(context.Background(), cli, closedURL, "76561198000000000", secretKey)
	if err == nil {
		t.Fatalf("expected error from closed server")
	}
	if strings.Contains(err.Error(), secretKey) {
		t.Fatalf("Steam API key leaked in error: %v", err)
	}
}
