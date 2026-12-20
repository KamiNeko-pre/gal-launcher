package integration

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
)

func TestResolveLunaExecutableAndBuildSpec(t *testing.T) {
	dir := t.TempDir()
	normalExe := filepath.Join(dir, "LunaTranslator.exe")
	adminExe := filepath.Join(dir, "LunaTranslator_admin.exe")
	if err := os.WriteFile(normalExe, []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}

	// When LunaTranslator_admin.exe is absent, runAsAdmin=true must safely fall back to LunaTranslator.exe.
	gotFallback, err := ResolveLunaExecutable(normalExe, true)
	if err != nil || gotFallback != normalExe {
		t.Fatalf("expected fallback to %s when admin exe missing, got %s (err=%v)", normalExe, gotFallback, err)
	}

	if err := os.WriteFile(adminExe, []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}

	gotNormal, err := ResolveLunaExecutable(normalExe, false)
	if err != nil || gotNormal != normalExe {
		t.Fatalf("expected %s, got %s (err=%v)", normalExe, gotNormal, err)
	}
	gotAdmin, err := ResolveLunaExecutable(normalExe, true)
	if err != nil || gotAdmin != adminExe {
		t.Fatalf("expected %s when runAsAdmin=true, got %s (err=%v)", adminExe, gotAdmin, err)
	}

	profileDir, err := LunaProfileDir(dir, "game-123")
	if err != nil {
		t.Fatalf("LunaProfileDir failed: %v", err)
	}
	spec := BuildLunaLaunchSpec(gotAdmin, profileDir, true)
	if !spec.RunAsAdmin || !strings.Contains(spec.Arguments, "--userconfig=") || !strings.Contains(spec.Arguments, "game-123") {
		t.Fatalf("unexpected launch spec: %+v", spec)
	}

	if _, err := LunaProfileDir(dir, "../escape"); err == nil {
		t.Fatalf("expected path traversal rejection")
	}
}

func TestLaunchTextractorCLIDeliversAttachCommandNonBlocking(t *testing.T) {
	if os.Getenv("GAL_TEST_TEXTRACTOR_HELPER") == "1" {
		sc := bufio.NewScanner(os.Stdin)
		if sc.Scan() {
			outFile := os.Getenv("GAL_TEST_TEXTRACTOR_OUT")
			_ = os.WriteFile(outFile, []byte(sc.Text()), 0o644)
		}
		return
	}

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	outFile := filepath.Join(t.TempDir(), "captured.txt")
	t.Setenv("GAL_TEST_TEXTRACTOR_HELPER", "1")
	t.Setenv("GAL_TEST_TEXTRACTOR_OUT", outFile)
	// Pass -test.run via wrapper batch or directly? LaunchTextractorCLI spawns absPath with no args;
	// verify LaunchTextractorCLI with a real .cmd/.exe or helper: wait, Windows CreateProcess runs test binary directly!
	// Wait: test binary with no -test.run runs ALL tests unless filtered; so copy a tiny .cmd wrapper in TempDir?
	// No! LaunchTextractorCLI uses exec.CommandContext on absPath; a .bat/.cmd doesn't need extra args if it writes stdin via `set /p` or `findstr`!
	// Actually, write a 2-line .bat helper or use cmd! Wait: exec.CommandContext runs .bat via CreateProcess? On Windows Go exec.Command runs .bat via cmd only if resolved? No, CreateProcessW requires .exe or .bat!
	// Even cleaner: use Go compiled helper or check `powershell`? No, avoid powershell overhead.
	// Wait: we can compile a tiny test-only helper OR use `%SystemRoot%\System32\findstr.exe`? No! What about a `.bat` file in TempDir that calls `exe -test.run=^TestLaunchTextractorCLIDeliversAttachCommandNonBlocking$`!
	bat := filepath.Join(t.TempDir(), "TextractorCLI.bat")
	batBody := "@echo off\r\n\"" + exe + "\" -test.run=^TestLaunchTextractorCLIDeliversAttachCommandNonBlocking$\r\n"
	if err := os.WriteFile(bat, []byte(batBody), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd, err := LaunchTextractorCLI(ctx, bat, 9876, "")
	if err != nil || cmd == nil {
		t.Fatalf("LaunchTextractorCLI failed: %v", err)
	}
	if waitErr := cmd.Wait(); waitErr != nil {
		t.Fatalf("helper wait failed: %v", waitErr)
	}
	got, err := os.ReadFile(outFile)
	if err != nil || strings.TrimSpace(string(got)) != "attach -P9876" {
		t.Fatalf("expected 'attach -P9876', got %q (err=%v)", string(got), err)
	}
}

func TestExportLunaNounDictPreservesExistingConfig(t *testing.T) {
	profileDir := filepath.Join(t.TempDir(), "luna-profiles", "g1")
	if err := os.MkdirAll(profileDir, 0o755); err != nil {
		t.Fatal(err)
	}
	existing := `{"language": 0, "use_translater": true}`
	if err := os.WriteFile(filepath.Join(profileDir, "config.json"), []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}

	game := domain.Game{
		ID:            "g1",
		Title:         "樱之诗",
		OriginalTitle: "サクラノ詩",
		Developer:     "枕",
		TitleAliases:  []domain.TitleAlias{{Title: "Sakura no Uta", Language: "en"}},
	}
	res, err := ExportLunaNounDict(profileDir, game)
	if err != nil {
		t.Fatalf("ExportLunaNounDict failed: %v", err)
	}
	if res.EntryCount < 3 {
		t.Fatalf("expected >= 3 dict entries, got %d", res.EntryCount)
	}

	raw, err := os.ReadFile(res.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed["use_translater"] != true {
		t.Fatalf("expected existing config key preserved, got %+v", parsed)
	}
	dictRaw, ok := parsed["noundictconfig_ex"].([]any)
	if !ok || len(dictRaw) == 0 {
		t.Fatalf("missing noundictconfig_ex array: %+v", parsed)
	}
	for _, entry := range dictRaw {
		m := entry.(map[string]any)
		if m["dst"] == "" {
			t.Fatalf("empty dst entry violates LunaTranslator noundict.py contract: %+v", m)
		}
	}
}

func TestBuildAndWriteTextractorCommands(t *testing.T) {
	cmds := BuildTextractorAttachCommand(4242, "HQN-4@123456")
	if len(cmds) != 2 || cmds[0] != "attach -P4242" || cmds[1] != "HQN-4@123456" {
		t.Fatalf("unexpected commands: %+v", cmds)
	}
	var buf bytes.Buffer
	if err := WriteTextractorCommands(&buf, 4242, "HQN-4@123456"); err != nil {
		t.Fatalf("WriteTextractorCommands failed: %v", err)
	}
	if buf.String() != "attach -P4242\nHQN-4@123456\n" {
		t.Fatalf("unexpected pipe output: %q", buf.String())
	}
}

func TestExportLunaNounDictHandlesUTF8BOMAndRefusesCorruptConfig(t *testing.T) {
	dir := t.TempDir()
	bomDir := filepath.Join(dir, "bom")
	if err := os.MkdirAll(bomDir, 0o755); err != nil {
		t.Fatal(err)
	}
	bomPayload := append([]byte{0xEF, 0xBB, 0xBF}, []byte(`{"ocr": {"lang": "ja"}, "use_translater": true}`)...)
	if err := os.WriteFile(filepath.Join(bomDir, "config.json"), bomPayload, 0o644); err != nil {
		t.Fatal(err)
	}

	game := domain.Game{ID: "g-bom", Title: "千恋万花", OriginalTitle: "千恋＊万花", Developer: "Yuzusoft"}
	res, err := ExportLunaNounDict(bomDir, game)
	if err != nil {
		t.Fatalf("ExportLunaNounDict with UTF-8 BOM failed: %v", err)
	}
	raw, _ := os.ReadFile(res.FilePath)
	var cfg map[string]any
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg["use_translater"] != true || cfg["ocr"] == nil {
		t.Fatalf("expected existing BOM config keys preserved, got %+v", cfg)
	}
	if _, ok := cfg["noundictconfig_ex"].([]any); !ok {
		t.Fatalf("expected noundictconfig_ex written")
	}

	// Corrupt config.json must fail without overwriting existing bytes.
	corruptDir := filepath.Join(dir, "corrupt")
	if err := os.MkdirAll(corruptDir, 0o755); err != nil {
		t.Fatal(err)
	}
	corruptBytes := []byte(`{"ocr": broken json`)
	corruptPath := filepath.Join(corruptDir, "config.json")
	if err := os.WriteFile(corruptPath, corruptBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ExportLunaNounDict(corruptDir, game); err == nil {
		t.Fatalf("expected error on corrupt config.json")
	}
	after, _ := os.ReadFile(corruptPath)
	if !bytes.Equal(after, corruptBytes) {
		t.Fatalf("corrupt config.json was overwritten! got %q", string(after))
	}
}
