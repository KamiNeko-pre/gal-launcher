//go:build windows

package win32

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ProxyRoute describes a resolved network proxy route for a target URL.
type ProxyRoute struct {
	Mode        string   `json:"mode"` // "direct" | "proxy"
	ProxyURL    string   `json:"proxyUrl,omitempty"`
	HTTPProxy   string   `json:"httpProxy,omitempty"`
	HTTPSProxy  string   `json:"httpsProxy,omitempty"`
	BypassRules []string `json:"bypassRules,omitempty"`
	Source      string   `json:"source"` // "winhttp_pac" | "winhttp_static" | "winhttp_direct" | "explicit_port" | "env_fallback"
}

// ProxyResolver resolves per-URL proxy routing for HTTP clients.
type ProxyResolver interface {
	ResolveProxy(ctx context.Context, targetURL string) (ProxyRoute, error)
	IsSystemProxyConfigured(ctx context.Context) (bool, error)
}

var (
	modWinHTTP                              = windows.NewLazySystemDLL("winhttp.dll")
	modKernel32                             = windows.NewLazySystemDLL("kernel32.dll")
	procWinHttpOpen                         = modWinHTTP.NewProc("WinHttpOpen")
	procWinHttpCloseHandle                  = modWinHTTP.NewProc("WinHttpCloseHandle")
	procWinHttpGetIEProxyConfigForCurrentUser = modWinHTTP.NewProc("WinHttpGetIEProxyConfigForCurrentUser")
	procWinHttpGetProxyForUrl               = modWinHTTP.NewProc("WinHttpGetProxyForUrl")
	procGlobalFree                          = modKernel32.NewProc("GlobalFree")
)

const (
	winhttpAccessTypeDefaultProxy uint32 = 0
	winhttpAccessTypeNoProxy      uint32 = 1
	winhttpAccessTypeNamedProxy   uint32 = 3

	winhttpAutoProxyAutoDetect uint32 = 0x00000001
	winhttpAutoProxyConfigURL  uint32 = 0x00000002

	winhttpAutoDetectTypeDHCP uint32 = 0x00000001
	winhttpAutoDetectTypeDNSA uint32 = 0x00000002
)

type winHttpCurrentUserIEProxyConfig struct {
	FAutoDetect       int32
	LpszAutoConfigURL *uint16
	LpszProxy         *uint16
	LpszProxyBypass   *uint16
}

type winHttpAutoProxyOptions struct {
	DwFlags                uint32
	DwAutoDetectFlags      uint32
	LpszAutoConfigURL      *uint16
	LpvReserved            uintptr
	DwReserved             uint32
	FAutoLogonIfChallenged int32
}

type winHttpProxyInfo struct {
	DwAccessType    uint32
	LpszProxy       *uint16
	LpszProxyBypass *uint16
}

// WinHTTPProxyResolver resolves Windows system proxy & PAC settings via WinHTTP APIs.
type WinHTTPProxyResolver struct {
	UserAgent string
}

// NewWinHTTPProxyResolver constructs a WinHTTP-backed system proxy resolver.
func NewWinHTTPProxyResolver() *WinHTTPProxyResolver {
	return &WinHTTPProxyResolver{UserAgent: "Gal Launcher/2.0"}
}

func freeGlobalUTF16(ptr *uint16) {
	if ptr != nil {
		_, _, _ = procGlobalFree.Call(uintptr(unsafe.Pointer(ptr)))
	}
}

// IsSystemProxyConfigured checks whether Windows IE/WinINET auto-detect, PAC, or static proxy is enabled.
func (r *WinHTTPProxyResolver) IsSystemProxyConfigured(_ context.Context) (bool, error) {
	var cfg winHttpCurrentUserIEProxyConfig
	ok, _, err := procWinHttpGetIEProxyConfigForCurrentUser.Call(uintptr(unsafe.Pointer(&cfg)))
	if ok == 0 {
		return false, fmt.Errorf("WinHttpGetIEProxyConfigForCurrentUser failed: %w", err)
	}
	defer freeGlobalUTF16(cfg.LpszAutoConfigURL)
	defer freeGlobalUTF16(cfg.LpszProxy)
	defer freeGlobalUTF16(cfg.LpszProxyBypass)

	autoConfigURL := strings.TrimSpace(windows.UTF16PtrToString(cfg.LpszAutoConfigURL))
	staticProxy := strings.TrimSpace(windows.UTF16PtrToString(cfg.LpszProxy))
	return cfg.FAutoDetect != 0 || autoConfigURL != "" || staticProxy != "", nil
}

// ResolveProxy queries Windows system proxy settings (including WPAD/PAC scripts) for targetURL.
func (r *WinHTTPProxyResolver) ResolveProxy(ctx context.Context, targetURL string) (ProxyRoute, error) {
	if err := ctx.Err(); err != nil {
		return ProxyRoute{}, err
	}
	parsed, err := url.Parse(strings.TrimSpace(targetURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return ProxyRoute{}, fmt.Errorf("invalid target URL %q", targetURL)
	}

	var cfg winHttpCurrentUserIEProxyConfig
	ok, _, callErr := procWinHttpGetIEProxyConfigForCurrentUser.Call(uintptr(unsafe.Pointer(&cfg)))
	if ok == 0 {
		return ProxyRoute{}, fmt.Errorf("WinHttpGetIEProxyConfigForCurrentUser failed: %w", callErr)
	}
	defer freeGlobalUTF16(cfg.LpszAutoConfigURL)
	defer freeGlobalUTF16(cfg.LpszProxy)
	defer freeGlobalUTF16(cfg.LpszProxyBypass)

	autoConfigURL := strings.TrimSpace(windows.UTF16PtrToString(cfg.LpszAutoConfigURL))
	staticProxy := strings.TrimSpace(windows.UTF16PtrToString(cfg.LpszProxy))
	staticBypass := strings.TrimSpace(windows.UTF16PtrToString(cfg.LpszProxyBypass))

	if cfg.FAutoDetect != 0 || autoConfigURL != "" {
		route, pacErr := r.resolveWithPAC(targetURL, parsed, cfg.FAutoDetect != 0, autoConfigURL)
		if pacErr == nil {
			return route, nil
		}
		if staticProxy == "" {
			return ProxyRoute{Mode: "direct", Source: "winhttp_direct"}, nil
		}
	}

	if staticProxy != "" {
		return BuildRouteFromWinHTTPStrings(staticProxy, staticBypass, parsed.Scheme, parsed.Hostname(), "winhttp_static"), nil
	}
	return ProxyRoute{Mode: "direct", Source: "winhttp_direct"}, nil
}

// CompositeProxyResolver combines explicit PROXY_PORT, WinHTTP system/PAC proxy, and optional env fallback.
type CompositeProxyResolver struct {
	ExplicitPort string
	System       ProxyResolver
	Getenv       func(string) string
	EnvFallback  bool
}

// IsSystemProxyConfigured delegates to the underlying system proxy resolver.
func (c *CompositeProxyResolver) IsSystemProxyConfigured(ctx context.Context) (bool, error) {
	if c.System == nil {
		return false, nil
	}
	return c.System.IsSystemProxyConfigured(ctx)
}

// ResolveProxy resolves explicit port -> system/PAC -> optional env fallback.
func (c *CompositeProxyResolver) ResolveProxy(ctx context.Context, targetURL string) (ProxyRoute, error) {
	getenv := c.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	portVal := c.ExplicitPort
	if portVal == "" {
		portVal = getenv("PROXY_PORT")
	}
	if portVal != "" {
		port, err := ValidateProxyPort(portVal)
		if err != nil {
			return ProxyRoute{}, err
		}
		if port > 0 {
			return ProxyRoute{
				Mode:     "proxy",
				ProxyURL: fmt.Sprintf("http://127.0.0.1:%d", port),
				Source:   "explicit_port",
			}, nil
		}
	}

	parsed, err := url.Parse(strings.TrimSpace(targetURL))
	if err != nil {
		return ProxyRoute{}, err
	}
	if c.System != nil {
		configured, cfgErr := c.System.IsSystemProxyConfigured(ctx)
		if cfgErr != nil {
			return ProxyRoute{}, cfgErr
		}
		if configured {
			return c.System.ResolveProxy(ctx, targetURL)
		}
	}
	// No system proxy configured (or no system resolver at all): environment proxies apply.
	if c.EnvFallback {
		envRoute, ok, envErr := EnvironmentProxyRoute(getenv, parsed.Scheme, parsed.Hostname())
		if envErr != nil {
			return ProxyRoute{}, envErr
		}
		if ok {
			return envRoute, nil
		}
	}
	return ProxyRoute{Mode: "direct", Source: "winhttp_direct"}, nil
}

func (r *WinHTTPProxyResolver) resolveWithPAC(targetURL string, parsed *url.URL, autoDetect bool, autoConfigURL string) (ProxyRoute, error) {
	agent := r.UserAgent
	if agent == "" {
		agent = "Gal Launcher/2.0"
	}
	agentPtr, err := windows.UTF16PtrFromString(agent)
	if err != nil {
		return ProxyRoute{}, err
	}
	hSession, _, err := procWinHttpOpen.Call(
		uintptr(unsafe.Pointer(agentPtr)),
		uintptr(winhttpAccessTypeNoProxy),
		0,
		0,
		0,
	)
	if hSession == 0 {
		return ProxyRoute{}, fmt.Errorf("WinHttpOpen failed: %w", err)
	}
	defer func() { _, _, _ = procWinHttpCloseHandle.Call(hSession) }()

	urlPtr, err := windows.UTF16PtrFromString(targetURL)
	if err != nil {
		return ProxyRoute{}, err
	}

	var opts winHttpAutoProxyOptions
	if autoDetect {
		opts.DwFlags |= winhttpAutoProxyAutoDetect
		opts.DwAutoDetectFlags = winhttpAutoDetectTypeDHCP | winhttpAutoDetectTypeDNSA
	}
	if autoConfigURL != "" {
		pacPtr, err := windows.UTF16PtrFromString(autoConfigURL)
		if err != nil {
			return ProxyRoute{}, err
		}
		opts.DwFlags |= winhttpAutoProxyConfigURL
		opts.LpszAutoConfigURL = pacPtr
	}
	opts.FAutoLogonIfChallenged = 1

	var info winHttpProxyInfo
	ok, _, callErr := procWinHttpGetProxyForUrl.Call(
		hSession,
		uintptr(unsafe.Pointer(urlPtr)),
		uintptr(unsafe.Pointer(&opts)),
		uintptr(unsafe.Pointer(&info)),
	)
	if ok == 0 {
		return ProxyRoute{}, fmt.Errorf("WinHttpGetProxyForUrl failed: %w", callErr)
	}
	defer freeGlobalUTF16(info.LpszProxy)
	defer freeGlobalUTF16(info.LpszProxyBypass)

	if info.DwAccessType == winhttpAccessTypeNoProxy {
		return ProxyRoute{Mode: "direct", Source: "winhttp_pac"}, nil
	}
	proxyStr := strings.TrimSpace(windows.UTF16PtrToString(info.LpszProxy))
	bypassStr := strings.TrimSpace(windows.UTF16PtrToString(info.LpszProxyBypass))
	return BuildRouteFromWinHTTPStrings(proxyStr, bypassStr, parsed.Scheme, parsed.Hostname(), "winhttp_pac"), nil
}

