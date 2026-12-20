package steamimport

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestReviewSteamScanCarriesMeasurementPresence(t *testing.T) {
	root := t.TempDir()
	apps := filepath.Join(root, "steamapps")
	os.MkdirAll(apps, 0755)
	for _, id := range []string{"10", "11"} {
		os.WriteFile(filepath.Join(apps, "appmanifest_"+id+".acf"), []byte(`"AppState" { "appid" "`+id+`" "name" "VN" "installdir" "VN" }`), 0644)
	}
	cfg := filepath.Join(root, "userdata", "1", "config")
	os.MkdirAll(cfg, 0755)
	os.WriteFile(filepath.Join(cfg, "localconfig.vdf"), []byte(`"UserLocalConfigStore" { "Software" { "Valve" { "Steam" { "Apps" { "10" { "Playtime" "0" } "11" { "LastPlayed" "100" } } } } } }`), 0644)
	r, err := ScanLocalSteam(root)
	if err != nil || len(r.Games) != 2 {
		t.Fatalf("%v %+v", err, r)
	}
	for _, g := range r.Games {
		b, _ := json.Marshal(g)
		var wire struct{ HasPlaytime bool }
		json.Unmarshal(b, &wire)
		if wire.HasPlaytime != (g.AppID == 10) {
			t.Errorf("invalid presence app %d: %s", g.AppID, b)
		}
	}
}
func TestReviewAmbiguousSteamExeNotOffered(t *testing.T) {
	d := t.TempDir()
	for _, n := range []string{"config.exe", "VisualNovel.exe"} {
		os.WriteFile(filepath.Join(d, n), nil, 0644)
	}
	if got := detectPrimaryExe(d); got != "" {
		t.Fatalf("ambiguous EXEs implicitly picked %q", got)
	}
}
