package media

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func createSolidPNG(t *testing.T, path string, w, h int, c color.RGBA) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create png: %v", err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
}

func createSolidJPEG(t *testing.T, path string, w, h int, c color.RGBA) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create jpg: %v", err)
	}
	defer f.Close()
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("encode jpg: %v", err)
	}
}

func TestArchiverSHA256NoCollisionAndOriginalUntouched(t *testing.T) {
	root := t.TempDir()
	archiveDir := filepath.Join(root, "assets")
	archiver, err := NewArchiver(archiveDir)
	if err != nil {
		t.Fatalf("NewArchiver: %v", err)
	}

	pathA := filepath.Join(root, "游戏A", "cover.jpg")
	pathB := filepath.Join(root, "游戏B", "cover.jpg")
	pathC := filepath.Join(root, "游戏C", "cover.jpg")
	createSolidJPEG(t, pathA, 100, 100, color.RGBA{R: 255, A: 255})
	createSolidJPEG(t, pathB, 100, 100, color.RGBA{B: 255, A: 255})
	createSolidJPEG(t, pathC, 100, 100, color.RGBA{R: 255, A: 255})

	origA, _ := os.ReadFile(pathA)
	origB, _ := os.ReadFile(pathB)

	resA, err := archiver.ArchiveFile(pathA)
	if err != nil {
		t.Fatalf("ArchiveFile A: %v", err)
	}
	resB, err := archiver.ArchiveFile(pathB)
	if err != nil {
		t.Fatalf("ArchiveFile B: %v", err)
	}
	resC, err := archiver.ArchiveFile(pathC)
	if err != nil {
		t.Fatalf("ArchiveFile C: %v", err)
	}

	if resA.SHA256 == resB.SHA256 || resA.Path == resB.Path {
		t.Fatalf("same-filename different-content images collided: A=%+v B=%+v", resA, resB)
	}
	if resC.SHA256 != resA.SHA256 || !resC.Reused {
		t.Fatalf("identical content should deduplicate and reuse: A=%+v C=%+v", resA, resC)
	}

	// Original source files must remain untouched.
	afterA, _ := os.ReadFile(pathA)
	afterB, _ := os.ReadFile(pathB)
	if !bytes.Equal(origA, afterA) || !bytes.Equal(origB, afterB) {
		t.Fatalf("original files were modified")
	}
}

func TestArchiverConcurrentArchiveBytes(t *testing.T) {
	archiver, err := NewArchiver(filepath.Join(t.TempDir(), "assets"))
	if err != nil {
		t.Fatalf("NewArchiver: %v", err)
	}
	payload := []byte("CONCURRENT_PNG_PAYLOAD_BYTES")
	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	hashes := make(chan string, workers)
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			res, err := archiver.ArchiveBytes(payload, ".png")
			errs <- err
			hashes <- res.SHA256
		}()
	}
	wg.Wait()
	close(errs)
	close(hashes)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent ArchiveBytes failed: %v", err)
		}
	}
	var first string
	for h := range hashes {
		if first == "" {
			first = h
		} else if h != first {
			t.Fatalf("inconsistent hashes: %q vs %q", h, first)
		}
	}
}

func TestThumbnailCacheWidthsMtimeFallbackAndCleanup(t *testing.T) {
	root := t.TempDir()
	cacheDir := filepath.Join(root, "cache", "thumbnails")
	tc, err := NewThumbnailCache(cacheDir, 10*1024*1024)
	if err != nil {
		t.Fatalf("NewThumbnailCache: %v", err)
	}

	largePath := filepath.Join(root, "日本語 フォルダ", "hero banner.png")
	createSolidPNG(t, largePath, 2400, 1200, color.RGBA{R: 120, G: 200, B: 80, A: 255})

	// 1. 480px card thumbnail
	thumbRes, err := tc.GetOrCreate(largePath, DefaultThumbWidth)
	if err != nil {
		t.Fatalf("GetOrCreate thumb: %v", err)
	}
	if thumbRes.CacheHit || thumbRes.IsOriginal {
		t.Fatalf("expected fresh generated thumb, got %+v", thumbRes)
	}
	fThumb, err := os.Open(thumbRes.Path)
	if err != nil {
		t.Fatalf("open thumb: %v", err)
	}
	cfgThumb, _, err := image.DecodeConfig(fThumb)
	_ = fThumb.Close()
	if err != nil || cfgThumb.Width != DefaultThumbWidth || cfgThumb.Height != 240 {
		t.Fatalf("unexpected thumb dimensions %+v, err=%v", cfgThumb, err)
	}

	// 2. Second request hits cache
	thumbHit, err := tc.GetOrCreate(largePath, DefaultThumbWidth)
	if err != nil || !thumbHit.CacheHit || thumbHit.Path != thumbRes.Path {
		t.Fatalf("expected cache hit on second call, got %+v (err=%v)", thumbHit, err)
	}

	// 3. Updating mtime invalidates cache key cleanly
	newMtime := time.Now().Add(2 * time.Minute)
	if err := os.Chtimes(largePath, newMtime, newMtime); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	thumbUpdated, err := tc.GetOrCreate(largePath, DefaultThumbWidth)
	if err != nil || thumbUpdated.CacheHit || thumbUpdated.Path == thumbRes.Path {
		t.Fatalf("expected new cache entry after mtime change, got %+v (err=%v)", thumbUpdated, err)
	}

	// 4. 1600px hero resize
	heroRes, err := tc.GetOrCreate(largePath, DefaultHeroWidth)
	if err != nil {
		t.Fatalf("GetOrCreate hero: %v", err)
	}
	fHero, _ := os.Open(heroRes.Path)
	cfgHero, _, _ := image.DecodeConfig(fHero)
	_ = fHero.Close()
	if cfgHero.Width != DefaultHeroWidth || cfgHero.Height != 800 {
		t.Fatalf("unexpected hero dimensions %+v", cfgHero)
	}

	// 5. Small image is never upscaled and returns original
	smallPath := filepath.Join(root, "small.png")
	createSolidPNG(t, smallPath, 300, 200, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	smallRes, err := tc.GetOrCreate(smallPath, DefaultThumbWidth)
	if err != nil || !smallRes.IsOriginal || smallRes.Path != smallPath {
		t.Fatalf("expected original for small image, got %+v (err=%v)", smallRes, err)
	}

	// 6. Corrupt/unsupported bytes fall back gracefully to original without crashing
	corruptImg := filepath.Join(root, "weird.webp")
	_ = os.WriteFile(corruptImg, []byte("not-a-valid-webp-payload"), 0o644)
	weirdRes, err := tc.GetOrCreate(corruptImg, DefaultThumbWidth)
	if err != nil || !weirdRes.IsOriginal || weirdRes.Path != corruptImg {
		t.Fatalf("expected graceful original fallback on unsupported/corrupt image, got %+v (err=%v)", weirdRes, err)
	}

	// 7. Cache cleanup respects in-use paths and evicts oldest under limit
	cleanRes, err := tc.CleanToLimit(1, map[string]bool{heroRes.Path: true})
	if err != nil {
		t.Fatalf("CleanToLimit: %v", err)
	}
	if len(cleanRes.Deleted) == 0 {
		t.Fatalf("expected oldest thumbnails to be evicted")
	}
	if _, err := os.Stat(heroRes.Path); err != nil {
		t.Fatalf("in-use hero cache file was wrongly deleted: %v", err)
	}
}

func TestMediaHTTPHandlerWindowsUnicodeAndValidation(t *testing.T) {
	root := t.TempDir()
	cacheDir := filepath.Join(root, "cache")
	tc, err := NewThumbnailCache(cacheDir, 10*1024*1024)
	if err != nil {
		t.Fatalf("NewThumbnailCache: %v", err)
	}

	unicodeDir := filepath.Join(root, "我的 Galgame", "サクラノ詩")
	imgPath := filepath.Join(unicodeDir, "cover 01.jpg")
	createSolidJPEG(t, imgPath, 1920, 1080, color.RGBA{R: 200, G: 100, B: 50, A: 255})

	percentImg := filepath.Join(unicodeDir, "100%橙汁 cover.jpg")
	createSolidJPEG(t, percentImg, 800, 600, color.RGBA{R: 50, G: 180, B: 220, A: 255})

	archiver, err := NewArchiver(filepath.Join(root, "assets"))
	if err != nil {
		t.Fatalf("NewArchiver: %v", err)
	}
	archived, err := archiver.ArchiveFile(imgPath)
	if err != nil {
		t.Fatalf("ArchiveFile: %v", err)
	}

	nonImgPath := filepath.Join(unicodeDir, "game.exe")
	_ = os.WriteFile(nonImgPath, []byte("MZ"), 0o644)

	handler := NewHandler(HandlerConfig{
		ThumbCache:   tc,
		Archiver:     archiver,
		AllowedRoots: []string{root},
		Next: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("frontend-asset"))
		}),
	})

	// /media/thumb with Windows Unicode + spaces path (mutable ?path= must NOT send immutable)
	reqThumb := httptest.NewRequest(http.MethodGet, "/media/thumb?path="+url.QueryEscape(imgPath), nil)
	recThumb := httptest.NewRecorder()
	handler.ServeHTTP(recThumb, reqThumb)
	if recThumb.Code != http.StatusOK {
		t.Fatalf("thumb expected 200, got %d: %s", recThumb.Code, recThumb.Body.String())
	}
	ccMutable := recThumb.Header().Get("Cache-Control")
	if strings.Contains(ccMutable, "immutable") || !strings.Contains(ccMutable, "no-cache") || recThumb.Header().Get("ETag") == "" {
		t.Fatalf("expected non-immutable cache headers on mutable ?path= response, got %q", ccMutable)
	}
	cfgThumb, _, err := image.DecodeConfig(bytes.NewReader(recThumb.Body.Bytes()))
	if err != nil || cfgThumb.Width != DefaultThumbWidth {
		t.Fatalf("expected 480px thumb image, got %+v (err=%v)", cfgThumb, err)
	}

	// /media/thumb/<encoded> with literal '%' in filename ("100%橙汁 cover.jpg")
	encodedPercentPath := "/media/thumb/" + strings.ReplaceAll(url.PathEscape(filepath.ToSlash(percentImg)), "%2F", "/")
	reqPercent := httptest.NewRequest(http.MethodGet, encodedPercentPath, nil)
	recPercent := httptest.NewRecorder()
	handler.ServeHTTP(recPercent, reqPercent)
	if recPercent.Code != http.StatusOK {
		t.Fatalf("expected 200 for literal %% filename, got %d: %s", recPercent.Code, recPercent.Body.String())
	}

	// Immutable content-addressed hash route /media/thumb/{sha256} and /media/raw/{sha256}
	reqHash := httptest.NewRequest(http.MethodGet, "/media/thumb/"+archived.SHA256+"?w=480", nil)
	recHash := httptest.NewRecorder()
	handler.ServeHTTP(recHash, reqHash)
	if recHash.Code != http.StatusOK || !strings.Contains(recHash.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("expected 200 immutable for hash route, got %d (%q)", recHash.Code, recHash.Header().Get("Cache-Control"))
	}

	// Relative path must be rejected even when AllowedRoots is empty
	openHandler := NewHandler(HandlerConfig{ThumbCache: tc})
	reqRel := httptest.NewRequest(http.MethodGet, "/media/raw?path=relative.jpg", nil)
	recRel := httptest.NewRecorder()
	openHandler.ServeHTTP(recRel, reqRel)
	if recRel.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for relative path, got %d", recRel.Code)
	}

	// /media/hero
	reqHero := httptest.NewRequest(http.MethodGet, "/media/hero?path="+url.QueryEscape(imgPath), nil)
	recHero := httptest.NewRecorder()
	handler.ServeHTTP(recHero, reqHero)
	if recHero.Code != http.StatusOK {
		t.Fatalf("hero expected 200, got %d", recHero.Code)
	}
	cfgHero, _, err := image.DecodeConfig(bytes.NewReader(recHero.Body.Bytes()))
	if err != nil || cfgHero.Width != DefaultHeroWidth {
		t.Fatalf("expected 1600px hero image, got %+v (err=%v)", cfgHero, err)
	}

	// /media/raw returns exact original bytes
	origBytes, _ := os.ReadFile(imgPath)
	reqRaw := httptest.NewRequest(http.MethodGet, "/media/raw?path="+url.QueryEscape(imgPath), nil)
	recRaw := httptest.NewRecorder()
	handler.ServeHTTP(recRaw, reqRaw)
	if recRaw.Code != http.StatusOK || !bytes.Equal(recRaw.Body.Bytes(), origBytes) {
		t.Fatalf("raw response mismatch: status=%d len=%d vs %d", recRaw.Code, recRaw.Body.Len(), len(origBytes))
	}

	// Traversal rejection (raw .. segments before cleaning)
	rawTraversal := unicodeDir + `\..\..\..\secret.jpg`
	reqTrav := httptest.NewRequest(http.MethodGet, "/media/raw?path="+url.QueryEscape(rawTraversal), nil)
	recTrav := httptest.NewRecorder()
	handler.ServeHTTP(recTrav, reqTrav)
	if recTrav.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for traversal, got %d", recTrav.Code)
	}

	// Non-image extension rejection
	reqExe := httptest.NewRequest(http.MethodGet, "/media/raw?path="+url.QueryEscape(nonImgPath), nil)
	recExe := httptest.NewRecorder()
	handler.ServeHTTP(recExe, reqExe)
	if recExe.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for .exe, got %d", recExe.Code)
	}

	// Passthrough to Next handler
	reqNext := httptest.NewRequest(http.MethodGet, "/index.html", nil)
	recNext := httptest.NewRecorder()
	handler.ServeHTTP(recNext, reqNext)
	if recNext.Code != http.StatusOK || recNext.Body.String() != "frontend-asset" {
		t.Fatalf("expected passthrough to Next handler, got %d %q", recNext.Code, recNext.Body.String())
	}
}

func TestThumbnailOriginalMemCacheAndConditional304FastPath(t *testing.T) {
	root := t.TempDir()
	tc, err := NewThumbnailCache(filepath.Join(root, "thumbs"), 10*1024*1024)
	if err != nil {
		t.Fatalf("NewThumbnailCache: %v", err)
	}

	// Typical 1280x720 CG (<= 1600px hero width) must bypass full decode and cache its original decision.
	cgPath := filepath.Join(root, "cg_720p.jpg")
	createSolidJPEG(t, cgPath, 1280, 720, color.RGBA{R: 90, G: 140, B: 210, A: 255})

	first, err := tc.GetOrCreate(cgPath, DefaultHeroWidth)
	if err != nil || !first.IsOriginal || first.CacheHit {
		t.Fatalf("expected initial original fallback without cache hit, got %+v (err=%v)", first, err)
	}
	second, err := tc.GetOrCreate(cgPath, DefaultHeroWidth)
	if err != nil || !second.IsOriginal || !second.CacheHit || second.ETag != first.ETag {
		t.Fatalf("expected memCache hit for original-sized image on repeat call, got %+v (err=%v)", second, err)
	}

	handler := NewHandler(HandlerConfig{ThumbCache: tc, AllowedRoots: []string{root}})
	req1 := httptest.NewRequest(http.MethodGet, "/media/hero?path="+url.QueryEscape(cgPath), nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK || rec1.Header().Get("ETag") == "" {
		t.Fatalf("expected 200 with ETag, got %d etag=%q", rec1.Code, rec1.Header().Get("ETag"))
	}
	etag := rec1.Header().Get("ETag")

	// Conditional request with matching ETag returns fast 304 without body.
	req304 := httptest.NewRequest(http.MethodGet, "/media/hero?path="+url.QueryEscape(cgPath), nil)
	req304.Header.Set("If-None-Match", etag)
	rec304 := httptest.NewRecorder()
	handler.ServeHTTP(rec304, req304)
	if rec304.Code != http.StatusNotModified || rec304.Body.Len() != 0 || rec304.Header().Get("ETag") != etag {
		t.Fatalf("expected fast 304 Not Modified, got %d bodyLen=%d etag=%q", rec304.Code, rec304.Body.Len(), rec304.Header().Get("ETag"))
	}

	// Updating mtime invalidates the ETag so stale If-None-Match receives 200.
	nextTime := time.Now().Add(3 * time.Minute)
	if err := os.Chtimes(cgPath, nextTime, nextTime); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	reqStale := httptest.NewRequest(http.MethodGet, "/media/hero?path="+url.QueryEscape(cgPath), nil)
	reqStale.Header.Set("If-None-Match", etag)
	recStale := httptest.NewRecorder()
	handler.ServeHTTP(recStale, reqStale)
	if recStale.Code != http.StatusOK || recStale.Header().Get("ETag") == etag {
		t.Fatalf("expected 200 with new ETag after mtime change, got %d etag=%q", recStale.Code, recStale.Header().Get("ETag"))
	}
}
