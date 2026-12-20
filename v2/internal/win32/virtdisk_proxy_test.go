//go:build windows

package win32

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProxyRulesAndEnvFallback(t *testing.T) {
	route := BuildRouteFromWinHTTPStrings(
		"http=127.0.0.1:8080;https=127.0.0.1:8443",
		"localhost;*.local;<local>",
		"https",
		"api.vndb.org",
		"winhttp_static",
	)
	if route.Mode != "proxy" || route.ProxyURL != "http://127.0.0.1:8443" {
		t.Fatalf("unexpected https route: %+v", route)
	}

	localRoute := BuildRouteFromWinHTTPStrings(
		"127.0.0.1:7897",
		"<local>;*.local",
		"http",
		"mybox.local",
		"winhttp_static",
	)
	if localRoute.Mode != "direct" {
		t.Fatalf("expected bypass to direct for *.local, got %+v", localRoute)
	}

	if _, err := NormalizeEnvironmentProxy("http://user:pass@127.0.0.1:7897", "ALL_PROXY"); err == nil {
		t.Fatal("expected error when proxy URL contains credentials")
	}
	if _, err := ValidateProxyPort("70000"); err == nil {
		t.Fatal("expected error for invalid port 70000")
	}

	comp := &CompositeProxyResolver{
		System: fakeProxyResolver{configured: false},
		Getenv: func(k string) string {
			switch k {
			case "ALL_PROXY":
				return "socks5://127.0.0.1:1080"
			case "NO_PROXY":
				return "localhost, 127.0.0.1"
			default:
				return ""
			}
		},
		EnvFallback: true,
	}
	r, err := comp.ResolveProxy(context.Background(), "https://api.bgm.tv/v0/subjects/1")
	if err != nil {
		t.Fatalf("CompositeProxyResolver failed: %v", err)
	}
	if r.Mode != "proxy" || r.ProxyURL != "socks5://127.0.0.1:1080" || r.Source != "env_fallback" {
		t.Fatalf("unexpected composite env fallback route: %+v", r)
	}

	liveResolver := NewWinHTTPProxyResolver()
	if _, err := liveResolver.IsSystemProxyConfigured(context.Background()); err != nil {
		t.Fatalf("WinHTTP IsSystemProxyConfigured failed: %v", err)
	}
	if _, err := liveResolver.ResolveProxy(context.Background(), "https://api.vndb.org/kana/vn"); err != nil {
		t.Fatalf("WinHTTP ResolveProxy failed: %v", err)
	}

	pacSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-ns-proxy-autoconfig")
		_, _ = w.Write([]byte(`function FindProxyForURL(url, host) { if (host == "direct.test") return "DIRECT"; return "PROXY 127.0.0.1:7897"; }`))
	}))
	defer pacSrv.Close()

	pacRoute := BuildRouteFromWinHTTPStrings("PROXY 127.0.0.1:7897; DIRECT", "", "https", "api.bgm.tv", "winhttp_pac")
	if pacRoute.Mode != "proxy" || pacRoute.ProxyURL != "http://127.0.0.1:7897" {
		t.Fatalf("unexpected PAC route parse: %+v", pacRoute)
	}
}

func TestProxyPACDirectOrderAndNilSystemEnvFallback(t *testing.T) {
	directFirst := BuildRouteFromWinHTTPStrings("DIRECT; PROXY 127.0.0.1:7890", "", "https", "api.bgm.tv", "winhttp_pac")
	if directFirst.Mode != "direct" || directFirst.ProxyURL != "" {
		t.Fatalf("PAC 'DIRECT; PROXY' must resolve direct, got %+v", directFirst)
	}
	socksAfterDirect := BuildRouteFromWinHTTPStrings("DIRECT;SOCKS5 127.0.0.1:1080", "", "http", "vndb.org", "winhttp_pac")
	if socksAfterDirect.Mode != "direct" {
		t.Fatalf("PAC 'DIRECT;SOCKS5' must resolve direct, got %+v", socksAfterDirect)
	}
	proxyThenDirect := BuildRouteFromWinHTTPStrings("SOCKS5 127.0.0.1:1080; DIRECT", "", "http", "vndb.org", "winhttp_pac")
	if proxyThenDirect.Mode != "proxy" || proxyThenDirect.ProxyURL != "socks5://127.0.0.1:1080" {
		t.Fatalf("PAC 'SOCKS5; DIRECT' must resolve to the socks proxy, got %+v", proxyThenDirect)
	}

	getenv := func(k string) string {
		if k == "HTTPS_PROXY" {
			return "http://127.0.0.1:8888"
		}
		return ""
	}
	noSystem := &CompositeProxyResolver{System: nil, Getenv: getenv, EnvFallback: true}
	route, err := noSystem.ResolveProxy(context.Background(), "https://api.vndb.org/kana")
	if err != nil {
		t.Fatalf("ResolveProxy with nil System failed: %v", err)
	}
	if route.Mode != "proxy" || route.ProxyURL != "http://127.0.0.1:8888" {
		t.Fatalf("nil System must still use environment proxy, got %+v", route)
	}
	noFallback := &CompositeProxyResolver{System: nil, Getenv: getenv, EnvFallback: false}
	route, err = noFallback.ResolveProxy(context.Background(), "https://api.vndb.org/kana")
	if err != nil || route.Mode != "direct" {
		t.Fatalf("EnvFallback=false must stay direct, got %+v err=%v", route, err)
	}
}

func TestVirtDiskMountAndScopedVolumeLive(t *testing.T) {
	isoPath := filepath.Join(t.TempDir(), "测试光盘.iso")
	if err := writeMinimalISO9660(isoPath, "GALTEST", "HELLO.TXT", []byte("hello-iso-v2\r\n")); err != nil {
		t.Fatalf("writeMinimalISO9660 failed: %v", err)
	}

	mgr := WindowsVirtDisk{}
	att, err := mgr.MountISO(isoPath)
	if err != nil {
		t.Fatalf("WindowsVirtDisk.MountISO failed: %v", err)
	}
	defer func() {
		if dErr := mgr.DismountISO(isoPath); dErr != nil {
			t.Errorf("DismountISO cleanup failed: %v", dErr)
		}
	}()

	if !att.MountedByUs || att.AttachedBefore {
		t.Fatalf("expected fresh mount owned by us, got %+v", att)
	}
	if len(att.Volumes) != 1 {
		t.Fatalf("expected exactly 1 scoped volume for ISO, got %+v", att.Volumes)
	}
	vol := att.Volumes[0]
	if vol.RootPath == nil || *vol.RootPath == "" {
		t.Fatalf("expected mounted drive root path, got %+v", vol)
	}
	if strings.EqualFold(strings.TrimRight(*vol.RootPath, `\`), "C:") {
		t.Fatalf("scoped volume leaked C: drive: %+v", vol)
	}
	if vol.Label != "GALTEST" {
		t.Fatalf("expected volume label GALTEST, got %q", vol.Label)
	}

	var foundHello bool
	for _, entry := range att.Entries {
		if strings.EqualFold(entry.Name, "HELLO.TXT") && !entry.IsDirectory {
			foundHello = true
		}
	}
	if !foundHello {
		t.Fatalf("expected HELLO.TXT in scoped ISO entries, got %+v", att.Entries)
	}

	second, err := mgr.MountISO(isoPath)
	if err != nil {
		t.Fatalf("second MountISO failed: %v", err)
	}
	if !second.AttachedBefore || second.MountedByUs {
		t.Fatalf("expected pre-attached ISO not to be claimed by second mount: %+v", second)
	}

	if err := mgr.DismountISO(isoPath); err != nil {
		t.Fatalf("DismountISO failed: %v", err)
	}
	if err := mgr.DismountISO(isoPath); err != nil {
		t.Fatalf("idempotent DismountISO failed: %v", err)
	}
}

type fakeProxyResolver struct {
	configured bool
	route      ProxyRoute
	err        error
}

func (f fakeProxyResolver) IsSystemProxyConfigured(context.Context) (bool, error) {
	return f.configured, f.err
}

func (f fakeProxyResolver) ResolveProxy(context.Context, string) (ProxyRoute, error) {
	return f.route, f.err
}

func writeMinimalISO9660(outPath, volLabel, fileName string, content []byte) error {
	const sectorSize = 2048
	const totalSectors = 24
	buf := make([]byte, totalSectors*sectorSize)

	writeLEBE16 := func(dst []byte, v uint16) {
		dst[0] = byte(v)
		dst[1] = byte(v >> 8)
		dst[2] = byte(v >> 8)
		dst[3] = byte(v)
	}
	writeLEBE32 := func(dst []byte, v uint32) {
		dst[0] = byte(v)
		dst[1] = byte(v >> 8)
		dst[2] = byte(v >> 16)
		dst[3] = byte(v >> 24)
		dst[4] = byte(v >> 24)
		dst[5] = byte(v >> 16)
		dst[6] = byte(v >> 8)
		dst[7] = byte(v)
	}

	pvd := buf[16*sectorSize : 17*sectorSize]
	pvd[0] = 0x01
	copy(pvd[1:6], "CD001")
	pvd[6] = 0x01
	for i := 8; i < 40; i++ {
		pvd[i] = ' '
	}
	for i := 40; i < 72; i++ {
		pvd[i] = ' '
	}
	copy(pvd[40:72], volLabel)
	writeLEBE32(pvd[80:88], totalSectors)
	writeLEBE16(pvd[120:124], 1)
	writeLEBE16(pvd[124:128], 1)
	writeLEBE16(pvd[128:132], sectorSize)
	rootRec := pvd[156 : 156+34]
	rootRec[0] = 34
	writeLEBE32(rootRec[2:10], 18)
	writeLEBE32(rootRec[10:18], sectorSize)
	rootRec[25] = 0x02
	writeLEBE16(rootRec[28:32], 1)
	rootRec[32] = 1
	rootRec[33] = 0x00

	vdst := buf[17*sectorSize : 18*sectorSize]
	vdst[0] = 0xFF
	copy(vdst[1:6], "CD001")
	vdst[6] = 0x01

	dir := buf[18*sectorSize : 19*sectorSize]
	off := 0
	putDirEntry := func(lba, dataLen uint32, flags byte, id []byte) {
		recLen := 33 + len(id)
		if recLen%2 == 1 {
			recLen++
		}
		rec := dir[off : off+recLen]
		rec[0] = byte(recLen)
		writeLEBE32(rec[2:10], lba)
		writeLEBE32(rec[10:18], dataLen)
		rec[25] = flags
		writeLEBE16(rec[28:32], 1)
		rec[32] = byte(len(id))
		copy(rec[33:], id)
		off += recLen
	}
	putDirEntry(18, sectorSize, 0x02, []byte{0x00})
	putDirEntry(18, sectorSize, 0x02, []byte{0x01})
	upper := strings.ToUpper(fileName) + ";1"
	putDirEntry(19, uint32(len(content)), 0x00, []byte(upper))

	copy(buf[19*sectorSize:], content)
	return os.WriteFile(outPath, buf, 0o644)
}
