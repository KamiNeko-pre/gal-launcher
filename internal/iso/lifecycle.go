package iso

import (
	"context"
	"strings"
	"sync"
	"time"

	"gal-launcher-v2/internal/domain"
)

const (
	// DefaultShutdownAttempts and DefaultShutdownWait preserve legacy iso-shutdown.cjs retry bounds.
	DefaultShutdownAttempts = 4
	DefaultShutdownWait     = 500 * time.Millisecond
)

// ActiveSessionChecker reports active session ownership of ISO leases so an ISO is never
// dismounted while its game session is still running.
type ActiveSessionChecker interface {
	HasActiveSessionForLease(leaseID string) bool
	ActiveISOLeaseIDs() []string
}

// LifecycleManager coordinates pending-confirmation launch leases, active session ownership,
// busy-volume retries, and safe before-quit ISO cleanup.
type LifecycleManager struct {
	mounts       *MountManager
	retry        *ReleaseRetryManager
	sessions     ActiveSessionChecker
	onPendingUI  func(leaseID, errMsg string)
	shutdownWait time.Duration
	shutdownTry  int

	mu          sync.Mutex
	uncertain   map[string]struct{}
	quitStarted bool
}

// LifecycleConfig configures a LifecycleManager.
type LifecycleConfig struct {
	Mounts       *MountManager
	Sessions     ActiveSessionChecker
	RetryDelay   time.Duration
	AfterFunc    AfterFunc
	ShutdownWait time.Duration
	ShutdownTry  int
	OnPendingUI  func(leaseID, errMsg string)
}

// NewLifecycleManager builds a coordinated ISO lifecycle controller.
func NewLifecycleManager(cfg LifecycleConfig) *LifecycleManager {
	if cfg.Mounts == nil {
		cfg.Mounts = NewMountManager(nil, nil)
	}
	if cfg.ShutdownWait <= 0 {
		cfg.ShutdownWait = DefaultShutdownWait
	}
	if cfg.ShutdownTry <= 0 {
		cfg.ShutdownTry = DefaultShutdownAttempts
	}
	lm := &LifecycleManager{
		mounts:       cfg.Mounts,
		sessions:     cfg.Sessions,
		onPendingUI:  cfg.OnPendingUI,
		shutdownWait: cfg.ShutdownWait,
		shutdownTry:  cfg.ShutdownTry,
		uncertain:    make(map[string]struct{}),
	}
	lm.retry = NewReleaseRetryManager(cfg.Mounts.Release, cfg.RetryDelay, cfg.AfterFunc, func(leaseID string, res domain.ISOReleaseResult) {
		if !res.Released && res.Error != "" && lm.onPendingUI != nil {
			lm.onPendingUI(leaseID, res.Error)
		}
	})
	return lm
}

// Mounts returns the underlying MountManager.
func (l *LifecycleManager) Mounts() *MountManager {
	return l.mounts
}

// BeginLaunchAttempt marks leaseID as pending launch confirmation unless shutdown has begun.
// Callers MUST invoke this before dispatching the game executable so UI/quit cannot unmount early.
func (l *LifecycleManager) BeginLaunchAttempt(leaseID string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.quitStarted {
		return false
	}
	if strings.TrimSpace(leaseID) != "" {
		l.uncertain[leaseID] = struct{}{}
	}
	return true
}

// PromoteToSession transfers leaseID ownership from pending confirmation to the active session.
func (l *LifecycleManager) PromoteToSession(leaseID string) {
	if strings.TrimSpace(leaseID) == "" {
		return
	}
	l.mu.Lock()
	delete(l.uncertain, leaseID)
	l.mu.Unlock()
}

// ClearUncertain removes leaseID from pending-confirmation protection (only when launch did not run).
func (l *LifecycleManager) ClearUncertain(leaseID string) {
	if strings.TrimSpace(leaseID) == "" {
		return
	}
	l.mu.Lock()
	delete(l.uncertain, leaseID)
	l.mu.Unlock()
}

// RetainUncertain protects leaseID after its session ended without proof that the game exited
// (e.g. a frozen session was force-ended). Unlike BeginLaunchAttempt it also applies during quit;
// only an explicit ClearUncertain makes the lease releasable again.
func (l *LifecycleManager) RetainUncertain(leaseID string) {
	if strings.TrimSpace(leaseID) == "" {
		return
	}
	l.mu.Lock()
	l.uncertain[leaseID] = struct{}{}
	l.mu.Unlock()
}

// ReleaseBlockReason returns "launch-unconfirmed", "game-running", or "" if safe to unmount.
func (l *LifecycleManager) ReleaseBlockReason(leaseID string) string {
	id := strings.TrimSpace(leaseID)
	if id == "" {
		return ""
	}
	l.mu.Lock()
	_, isUncertain := l.uncertain[id]
	l.mu.Unlock()
	if isUncertain {
		return "launch-unconfirmed"
	}
	if l.sessions != nil && l.sessions.HasActiveSessionForLease(id) {
		return "game-running"
	}
	return ""
}

// Release attempts to release leaseID while enforcing running-session and pending-launch guards.
func (l *LifecycleManager) Release(leaseID string) domain.ISOReleaseResult {
	if reason := l.ReleaseBlockReason(leaseID); reason != "" {
		return domain.ISOReleaseResult{
			Released: false,
			Blocked:  true,
			Reason:   reason,
			Error:    "游戏仍在运行或尚未确认是否关闭，镜像已保留挂载",
		}
	}
	res := l.retry.Release(leaseID)
	if res.RetryScheduled && l.onPendingUI != nil {
		msg := res.Error
		if msg == "" {
			msg = "卷仍在使用"
		}
		l.onPendingUI(leaseID, msg)
	}
	return res
}

// BeforeQuit safely releases all unblocked ISO leases prior to application exit,
// strictly preserving any lease tied to a running or unconfirmed game launch.
func (l *LifecycleManager) BeforeQuit(ctx context.Context) map[string]domain.ISOReleaseResult {
	l.mu.Lock()
	l.quitStarted = true
	l.mu.Unlock()

	seen := make(map[string]struct{})
	var allIDs []string
	addUnique := func(ids []string) {
		for _, id := range ids {
			trimmed := strings.TrimSpace(id)
			if trimmed == "" {
				continue
			}
			if _, ok := seen[trimmed]; ok {
				continue
			}
			seen[trimmed] = struct{}{}
			allIDs = append(allIDs, trimmed)
		}
	}
	if l.sessions != nil {
		addUnique(l.sessions.ActiveISOLeaseIDs())
	}
	addUnique(l.mounts.LeaseIDs())
	addUnique(l.retry.PendingLeaseIDs())
	// Stop background retry timers before the shutdown release loop so a timer firing now
	// cannot dismount concurrently with (or after) the guarded quit decisions below.
	l.retry.Dispose()

	outcomes := make(map[string]domain.ISOReleaseResult, len(allIDs))
	for _, id := range allIDs {
		if reason := l.ReleaseBlockReason(id); reason != "" {
			outcomes[id] = domain.ISOReleaseResult{
				Released: false,
				Blocked:  true,
				Reason:   reason,
				Error:    "游戏仍在运行或尚未确认是否关闭，镜像已保留挂载",
			}
			continue
		}

		var finalRes domain.ISOReleaseResult
		for attempt := 0; attempt < l.shutdownTry; attempt++ {
			released, err := l.mounts.Release(id)
			if err == nil {
				finalRes = domain.ISOReleaseResult{Released: released}
				break
			}
			finalRes = domain.ISOReleaseResult{Released: false, Error: err.Error()}
			if attempt+1 >= l.shutdownTry {
				break
			}
			t := time.NewTimer(l.shutdownWait)
			select {
			case <-ctx.Done():
				t.Stop()
				outcomes[id] = finalRes
				return outcomes
			case <-t.C:
			}
		}
		outcomes[id] = finalRes
	}
	return outcomes
}
