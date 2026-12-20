package launcher

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/win32"
)

// Baseline records pre-launch processes inside a game directory so directory fallback
// attribution never claims an unrelated process that was already running.
type Baseline struct {
	State  string              `json:"state"` // "known" | "unknown"
	Reason string              `json:"reason,omitempty"`
	PIDs   map[uint32]struct{} `json:"pids,omitempty"`
}

// LaunchUnconfirmedError indicates the launch was dispatched, but Windows process identity
// could not be positively confirmed (e.g., unreadable process table or missing creation identity).
type LaunchUnconfirmedError struct {
	Message string
	Cause   error
}

func (e *LaunchUnconfirmedError) Error() string { return e.Message }
func (e *LaunchUnconfirmedError) Unwrap() error { return e.Cause }

// IsLaunchUnconfirmed reports whether err represents an unconfirmed launch where the game might be running.
func IsLaunchUnconfirmed(err error) bool {
	var ue *LaunchUnconfirmedError
	return errors.As(err, &ue)
}

// CaptureBaseline snapshots pre-existing processes whose ImagePath resides under monitorRoot.
// Retries once on transient snapshot failure and preserves "unknown" distinct from empty.
func CaptureBaseline(monitorRoot string, adapter ProcessAdapter) Baseline {
	if !IsUsableProcessRoot(monitorRoot) {
		return Baseline{State: "known", PIDs: map[uint32]struct{}{}}
	}
	if adapter == nil {
		adapter = Win32ProcessAdapter{}
	}
	prefix := strings.ToLower(strings.TrimRight(filepath.Clean(monitorRoot), `\/`) + `\`)
	for attempt := 0; attempt < 2; attempt++ {
		snap, err := adapter.Snapshot()
		if err != nil {
			continue
		}
		pids := make(map[uint32]struct{})
		for _, p := range snap {
			if p.PID > 0 && p.ImagePath != "" && strings.HasPrefix(strings.ToLower(filepath.Clean(p.ImagePath)), prefix) {
				pids[p.PID] = struct{}{}
			}
		}
		return Baseline{State: "known", PIDs: pids}
	}
	return Baseline{State: "unknown", Reason: "process-scan-unavailable"}
}

// ConfirmOptions configures bounded process-tree launch confirmation.
type ConfirmOptions struct {
	MonitorRoot    string
	Baseline       Baseline
	NotBeforeTicks int64
	Timeout        time.Duration
	RetryInterval  time.Duration
	Adapter        ProcessAdapter
	Sleep          func(context.Context, time.Duration) error
}

// ConfirmLaunchObservation polls Windows process snapshots within a bounded deadline to
// positively identify the launched game's live (PID, CreationTime) identities.
func ConfirmLaunchObservation(ctx context.Context, launched win32.LaunchProcessInfo, opts ConfirmOptions) ([]domain.ProcessIdentity, error) {
	if opts.Adapter == nil {
		opts.Adapter = Win32ProcessAdapter{}
	}
	if opts.Timeout <= 0 {
		opts.Timeout = DefaultConfirmTimeout
	}
	if opts.RetryInterval <= 0 {
		opts.RetryInterval = DefaultConfirmRetry
	}
	sleepFn := opts.Sleep
	if sleepFn == nil {
		sleepFn = sleepWithContext
	}

	deadline := time.Now().Add(opts.Timeout)
	var lastSnap []domain.ProcessIdentity
	var lastSnapErr error

	for {
		if err := ctx.Err(); err != nil {
			return nil, domain.WrapError(domain.ErrCancelled, "confirm", "启动确认已取消", "", err)
		}

		snap, err := opts.Adapter.Snapshot()
		lastSnap = snap
		lastSnapErr = err
		if err == nil {
			confirmed := collectLiveTree(snap, launched, opts.NotBeforeTicks)
			if len(confirmed) > 0 {
				return preferWindowOwners(confirmed, opts.Adapter), nil
			}
		}

		if time.Now().After(deadline) {
			break
		}
		if err := sleepFn(ctx, opts.RetryInterval); err != nil {
			return nil, domain.WrapError(domain.ErrCancelled, "confirm", "启动确认已取消", "", err)
		}
	}

	if lastSnapErr != nil {
		return nil, &LaunchUnconfirmedError{
			Message: "无法确认游戏进程，已尝试启动但未能确认运行状态；可稍后重试或检查游戏是否已启动",
			Cause:   lastSnapErr,
		}
	}

	if opts.Baseline.State == "known" && IsUsableProcessRoot(opts.MonitorRoot) {
		dirMatches := findNewDirectoryProcesses(lastSnap, opts.MonitorRoot, opts.Baseline, launched, opts.NotBeforeTicks)
		if len(dirMatches) > 0 {
			return preferWindowOwners(dirMatches, opts.Adapter), nil
		}
	} else if opts.Baseline.State != "known" {
		return nil, &LaunchUnconfirmedError{
			Message: "无法确认游戏进程，已尝试启动但未能确认运行状态；可稍后重试或检查游戏是否已启动",
		}
	}

	if launched.Exited && launched.ExitCode != nil && *launched.ExitCode != 0 {
		code := *launched.ExitCode
		codeStr := fmt.Sprintf("%d", code)
		if code < 0 {
			codeStr = fmt.Sprintf("%d (0x%08X)", code, uint32(code))
		}
		return nil, fmt.Errorf("启动程序异常退出（退出码 %s），未开始记录游玩时长。请检查启动文件、工作目录、运行库，或尝试开启转区/兼容模式", codeStr)
	}
	if launched.ProcessID > 0 && !launched.Exited {
		// Launched process existed at dispatch time, yet creation identity was unreadable or absent.
		for _, p := range lastSnap {
			if p.PID == launched.ProcessID && p.CreationTime <= 0 {
				return nil, &LaunchUnconfirmedError{
					Message: "游戏可能已经打开或处于提权/后台状态，但未能确认本次进程身份；本次未开始计时，请先检查游戏窗口或任务管理器，不要重复启动",
				}
			}
		}
	}
	if !launched.Exited && launched.ProcessID == 0 {
		return nil, &LaunchUnconfirmedError{
			Message: "已派发启动请求，但未能在进程列表中确认游戏启动（老游戏可能无窗口挂起或通过外部启动器转发）；请先检查任务管理器或游戏窗口",
		}
	}
	return nil, errors.New("启动程序已退出（老游戏可能闪退或需要兼容模式/转区/管理员权限），未检测到持续运行的游戏进程，未开始记录游玩时长。请检查启动文件和工作目录")
}

func collectLiveTree(snap []domain.ProcessIdentity, launched win32.LaunchProcessInfo, notBeforeTicks int64) []domain.ProcessIdentity {
	if launched.ProcessID == 0 {
		return nil
	}
	byPID := make(map[uint32]domain.ProcessIdentity, len(snap))
	for _, p := range snap {
		if p.PID > 0 {
			byPID[p.PID] = p
		}
	}

	knownParents := make(map[uint32]int64)
	// rootAdopted: the live launched process itself is part of the tree. Otherwise launched.ProcessID
	// is only a "virtual" parent used to find children spawned before the wrapper exited.
	rootAdopted := false
	// reuseCutoff: creation time of an unrelated process that now holds the exited wrapper's PID.
	// Only children created before it can belong to the original wrapper.
	var reuseCutoff int64
	root, rootLive := byPID[launched.ProcessID]
	switch {
	case rootLive && !launched.Exited:
		if root.CreationTime <= 0 {
			// Process exists in snapshot but creation time is unreadable: cannot confirm safely.
			return nil
		}
		if notBeforeTicks > 0 && root.CreationTime < notBeforeTicks {
			return nil
		}
		knownParents[root.PID] = root.CreationTime
		rootAdopted = true
	case rootLive && launched.Exited:
		// Trap #4: the wrapper already exited, so whoever holds its PID now is a reused PID.
		if root.CreationTime <= 0 {
			return nil
		}
		reuseCutoff = root.CreationTime
		knownParents[launched.ProcessID] = notBeforeTicks
	default:
		// Wrapper is gone from the snapshot (exited before or after WaitExitTimeout): match children
		// that still reference its PID and were created at/after launch.
		knownParents[launched.ProcessID] = notBeforeTicks
	}

	changed := true
	for changed {
		changed = false
		for _, p := range snap {
			if p.PID == 0 || p.CreationTime <= 0 {
				continue
			}
			if _, seen := knownParents[p.PID]; seen {
				continue
			}
			parentBirth, hasParent := knownParents[p.ParentPID]
			if !hasParent {
				continue
			}
			if parentBirth > 0 && p.CreationTime < parentBirth {
				continue
			}
			if notBeforeTicks > 0 && p.CreationTime < notBeforeTicks {
				continue
			}
			if reuseCutoff > 0 && p.ParentPID == launched.ProcessID && p.CreationTime >= reuseCutoff {
				continue
			}
			knownParents[p.PID] = p.CreationTime
			changed = true
		}
	}

	var confirmed []domain.ProcessIdentity
	for _, p := range snap {
		if !rootAdopted && p.PID == launched.ProcessID {
			continue
		}
		if birth, ok := knownParents[p.PID]; ok && p.CreationTime > 0 && p.CreationTime == birth {
			confirmed = append(confirmed, p)
		}
	}
	return confirmed
}

func findNewDirectoryProcesses(
	snap []domain.ProcessIdentity,
	monitorRoot string,
	baseline Baseline,
	launched win32.LaunchProcessInfo,
	notBeforeTicks int64,
) []domain.ProcessIdentity {
	prefix := strings.ToLower(strings.TrimRight(filepath.Clean(monitorRoot), `\/`) + `\`)
	var out []domain.ProcessIdentity
	for _, p := range snap {
		if p.PID == 0 || p.CreationTime <= 0 {
			continue
		}
		if launched.Exited && p.PID == launched.ProcessID {
			continue
		}
		if _, preExisting := baseline.PIDs[p.PID]; preExisting {
			continue
		}
		if notBeforeTicks > 0 && p.CreationTime < notBeforeTicks {
			continue
		}
		if p.ImagePath != "" && strings.HasPrefix(strings.ToLower(filepath.Clean(p.ImagePath)), prefix) {
			out = append(out, p)
		}
	}
	return out
}

func preferWindowOwners(confirmed []domain.ProcessIdentity, adapter ProcessAdapter) []domain.ProcessIdentity {
	if len(confirmed) <= 1 || adapter == nil {
		return confirmed
	}
	pids := make([]uint32, 0, len(confirmed))
	for _, p := range confirmed {
		pids = append(pids, p.PID)
	}
	owners, err := adapter.WindowOwnerPIDs(pids)
	if err != nil || len(owners) == 0 {
		return confirmed
	}
	ownerSet := make(map[uint32]struct{}, len(owners))
	for _, pid := range owners {
		ownerSet[pid] = struct{}{}
	}
	var filtered []domain.ProcessIdentity
	for _, p := range confirmed {
		if _, ok := ownerSet[p.PID]; ok {
			filtered = append(filtered, p)
		}
	}
	// Order window owners first for window controls without discarding siblings from tracking.
	for _, p := range confirmed {
		if _, ok := ownerSet[p.PID]; !ok {
			filtered = append(filtered, p)
		}
	}
	if len(filtered) > 0 {
		return filtered
	}
	return confirmed
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
