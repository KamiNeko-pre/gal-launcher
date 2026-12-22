package app

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/integration"
	"gal-launcher-v2/internal/iso"
	"gal-launcher-v2/internal/launcher"
	"gal-launcher-v2/internal/session"
	"gal-launcher-v2/internal/steamimport"
	"gal-launcher-v2/internal/storage"
	"gal-launcher-v2/internal/win32"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows"
)

// PlayTimeAdjustmentPayload matches frontend SessionServiceAPI.applyPlayTimeAdjustment.
type PlayTimeAdjustmentPayload struct {
	GameID        string `json:"gameId"`
	TargetSeconds *int64 `json:"targetSeconds,omitempty"`
	Clear         bool   `json:"clear,omitempty"`
}

// RetrySessionSaveResult matches frontend SessionServiceAPI.retrySessionSave.
type RetrySessionSaveResult struct {
	OK bool `json:"ok"`
}

type steamObserverHandle struct {
	cancel context.CancelFunc
}

// SessionService exposes game launch, active session monitoring, and play-time adjustment.
type SessionService struct {
	scalingMu           sync.Mutex
	steamObserveMu      sync.Mutex
	steamObservers      map[string]*steamObserverHandle
	steamObserveTimeout time.Duration
	steamObservePoll    time.Duration
	steamRootFn         func() string
	c                   *Container
	adminOpsOverride    *adminMagpieOps
	launchTargetFn      func(win32.LaunchSpec) (win32.LaunchProcessInfo, error)
	launchTextractorFn  func(ctx context.Context, cliPath string, pid uint32, hookCode string) (*exec.Cmd, error)
	openURLFn           func(string) error
}

type adminMagpieOps struct {
	inspect     func(magpiePath string) integration.AdminMagpieProbe
	closeWindow func(pid uint32, timeout time.Duration) error
	launchAdmin func(spec win32.LaunchSpec) (win32.LaunchProcessInfo, error)
	waitReady   func(ctx context.Context, magpiePath string, magpiePID uint32) error
}

// LaunchGame validates, optionally mounts ISO / checks Locale Emulator & Magpie,
// launches the game executable, confirms process observation, and starts monotonic tracking.
func (s *SessionService) LaunchGame(gameId string, integrationSettings *domain.IntegrationSettings) (domain.LaunchResult, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return domain.LaunchResult{}, bErr
	}
	ctx := s.c.Context()
	game, err := repo.GetGame(ctx, gameId)
	if err != nil {
		return domain.LaunchResult{}, err
	}
	if game.Archived {
		return domain.LaunchResult{
			Launched: false,
			Reason:   domain.LaunchReasonMissingExecutable,
			Recovery: domain.LaunchRecoverySelectLaunchFile,
			Details:  "该作品已封存，请先取消封存并重新绑定启动文件",
		}, nil
	}
	if game.Status == domain.StatusWantToPlay && strings.TrimSpace(game.ExecutablePath) == "" && strings.TrimSpace(game.ISOPath) == "" {
		return domain.LaunchResult{
			Launched: false,
			Reason:   domain.LaunchReasonMissingExecutable,
			Recovery: domain.LaunchRecoverySelectLaunchFile,
			Details:  "该作品仍在愿望单中，尚未绑定本地启动文件",
		}, nil
	}
	if (game.CurrentSessionID != nil && *game.CurrentSessionID != "") || !s.c.Sessions.ReserveLaunch(gameId) {
		return domain.LaunchResult{
			Launched: false,
			Reason:   domain.LaunchReasonCancelled,
			Details:  s.diagnoseActiveLaunchBlock(game),
		}, nil
	}
	defer s.c.Sessions.ReleaseReservation(gameId)

	prefs, prefErr := repo.GetMachinePreferences(ctx)
	if prefErr != nil {
		return domain.LaunchResult{}, prefErr
	}
	effIntegration := s.resolveIntegrationSettings(prefs.Integration, integrationSettings)

	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(game.ExecutablePath)), "steam://") {
		plan, err := launcher.BuildLaunchPlan(game, nil)
		if err != nil {
			return domain.LaunchResult{
				Launched: false,
				Reason:   domain.LaunchReasonMissingExecutable,
				Recovery: domain.LaunchRecoverySelectLaunchFile,
				Details:  err.Error(),
			}, nil
		}
		return s.launchSteamSession(ctx, game, plan.ExecutablePath, effIntegration)
	}

	var isoLeaseID string
	var isoDrivePath string
	trackPlayTime := true

	cleanupUncertainISO := func() {
		if isoLeaseID != "" {
			s.c.ISO.ClearUncertain(isoLeaseID)
			res := s.c.ISO.Release(isoLeaseID)
			s.c.emitISOReleasePendingIfNeeded(isoLeaseID, res)
		}
	}

	if strings.TrimSpace(game.ISOPath) != "" {
		mountRes, mErr := s.c.ISO.Mounts().Mount(game.ISOPath, game.ISOPurpose)
		if mErr != nil {
			return domain.LaunchResult{
				Launched: false,
				Reason:   domain.LaunchReasonISOMountFailed,
				Details:  mErr.Error(),
			}, nil
		}
		isoLeaseID = mountRes.LeaseID
		trackPlayTime = mountRes.ShouldRecordPlayTime
		s.c.ISO.BeginLaunchAttempt(isoLeaseID)

		if strings.TrimSpace(game.ISOInternalPath) != "" {
			vol := iso.ResolveISOVolume(iso.VolumeQuery{
				Volumes:      mountRes.Volumes,
				RelativePath: game.ISOInternalPath,
				VolumeIndex:  game.ISOVolumeIndex,
				VolumeLabel:  game.ISOVolumeLabel,
				VolumeFS:     game.ISOVolumeFileSystem,
				Entries:      mountRes.Entries,
				FileExistsFunc: func(p string) bool {
					_, statErr := s.c.fsAdapter().Stat(p)
					return statErr == nil
				},
			})
			if vol == nil || vol.RootPath == nil || strings.TrimSpace(*vol.RootPath) == "" {
				cleanupUncertainISO()
				return domain.LaunchResult{
					Launched: false,
					Reason:   domain.LaunchReasonMissingISOEntry,
					Recovery: domain.LaunchRecoverySelectLaunchFile,
					Details:  "ISO 镜像中找不到指定的启动文件",
				}, nil
			}
			isoDrivePath = *vol.RootPath
			game.ExecutablePath = filepath.Join(isoDrivePath, filepath.FromSlash(game.ISOInternalPath))
		} else if len(mountRes.Volumes) > 0 && mountRes.Volumes[0].RootPath != nil {
			isoDrivePath = *mountRes.Volumes[0].RootPath
		}
	}

	launchGame := game
	monitorGame := game
	if strings.EqualFold(filepath.Ext(strings.TrimSpace(game.ExecutablePath)), ".lnk") {
		sc, scErr := s.c.shortcutReader()(game.ExecutablePath)
		if scErr != nil && strings.TrimSpace(game.LaunchTargetPath) == "" {
			cleanupUncertainISO()
			return domain.LaunchResult{
				Launched: false,
				Reason:   domain.LaunchReasonMissingExecutable,
				Recovery: domain.LaunchRecoverySelectLaunchFile,
				Details:  scErr.Error(),
			}, nil
		}
		lg, mg, rErr := launcher.ResolveShortcutLaunch(game, sc)
		if rErr != nil {
			cleanupUncertainISO()
			return domain.LaunchResult{
				Launched: false,
				Reason:   domain.LaunchReasonMissingExecutable,
				Recovery: domain.LaunchRecoverySelectLaunchFile,
				Details:  rErr.Error(),
			}, nil
		}
		launchGame, monitorGame = lg, mg
	}

	targetInsp := launcher.InspectLaunchTarget(launchGame.ExecutablePath, s.c.fsAdapter())
	if !targetInsp.Available {
		cleanupUncertainISO()
		detail := "找不到游戏启动文件：" + launchGame.ExecutablePath
		if targetInsp.Reason == string(domain.LaunchReasonLocationUnavailable) {
			detail = "启动路径所在磁盘或目录暂不可访问：" + launchGame.ExecutablePath
		}
		return domain.LaunchResult{
			Launched:     false,
			Reason:       domain.LaunchReason(targetInsp.Reason),
			ISODrivePath: isoDrivePath,
			Recovery:     domain.LaunchRecoverySelectLaunchFile,
			Details:      detail,
		}, nil
	}

	var localeOverride *launcher.LocaleLaunchOverride
	if launchGame.LocaleEmulator != nil && launchGame.LocaleEmulator.Enabled {
		leGame := launchGame
		if strings.TrimSpace(leGame.LocaleEmulator.ExecutablePath) == "" {
			cp := *leGame.LocaleEmulator
			cp.ExecutablePath = strings.TrimSpace(effIntegration.LocaleEmulatorPath)
			leGame.LocaleEmulator = &cp
		}
		lePlan, leErr := integration.PrepareLocaleEmulator(leGame, nil)
		if leErr != nil {
			cleanupUncertainISO()
			return domain.LaunchResult{
				Launched: false,
				Reason:   domain.LaunchReasonLocaleLaunchUnavailable,
				Recovery: integration.LocaleRecoveryAction(leErr),
				Details:  leErr.Error(),
			}, nil
		}
		if lePlan != nil {
			localeOverride = &launcher.LocaleLaunchOverride{
				ToolPath: lePlan.ToolPath,
				Args:     lePlan.Args,
				Cwd:      lePlan.Cwd,
			}
		}
	}

	plan, err := launcher.BuildLaunchPlan(launchGame, localeOverride)
	if err != nil {
		cleanupUncertainISO()
		return domain.LaunchResult{
			Launched: false,
			Reason:   domain.LaunchReasonMissingExecutable,
			Recovery: domain.LaunchRecoverySelectLaunchFile,
			Details:  err.Error(),
		}, nil
	}

	if wdResult, wdErr := launcher.InspectWorkingDirectory(plan, launchGame.LaunchTargetPath, s.c.fsAdapter()); wdErr != nil {
		cleanupUncertainISO()
		return domain.LaunchResult{}, wdErr
	} else if wdResult != nil {
		cleanupUncertainISO()
		wdResult.ISODrivePath = isoDrivePath
		return *wdResult, nil
	}

	var integrationWarning string
	magpiePath := strings.TrimSpace(effIntegration.MagpiePath)
	var warmErr error
	useMagpie := game.MagpieEnabled
	if useMagpie {
		if magpiePath == "" || !strings.EqualFold(filepath.Base(magpiePath), "Magpie.exe") {
			useMagpie = false
			warmErr = &integration.IntegrationError{Code: "missing", Message: "请先选择本机实际使用的 Magpie.exe。"}
		} else if info, statErr := s.c.fsAdapter().Stat(magpiePath); errors.Is(statErr, os.ErrNotExist) || (statErr == nil && info.IsDir()) {
			useMagpie = false
			warmErr = &integration.IntegrationError{Code: "missing_file", Message: "原先配置的位置找不到 Magpie.exe：" + magpiePath}
		}
	}

	var presetNeedsChange bool
	if useMagpie && game.MagpiePresetID != "" {
		if planRes, checkErr := integration.NeedsMagpiePresetApply(magpiePath, game.MagpiePresetID, nil, ""); checkErr != nil {
			appendIntegrationWarning(&integrationWarning, "Magpie 超分方案应用失败："+checkErr.Error())
		} else {
			presetNeedsChange = planRes.Changed
		}
	}

	applyPreset := func() {
		if !useMagpie || !presetNeedsChange || game.MagpiePresetID == "" {
			return
		}
		if _, presetErr := integration.ApplyMagpiePreset(magpiePath, game.MagpiePresetID, nil, ""); presetErr != nil {
			appendIntegrationWarning(&integrationWarning, "Magpie 超分方案应用失败："+presetErr.Error())
		} else {
			presetNeedsChange = false
		}
	}

	magpieStartedElevated := false
	magpieWarmed := false
	if useMagpie && plan.RunAsAdmin {
		ops := s.adminOps()
		probe := ops.inspect(magpiePath)
		switch {
		case probe.State == integration.AdminMagpieNone:
			applyPreset()
			ok, uacCancelled, warn := s.startElevatedMagpie(ctx, magpiePath, ops, "以管理员权限启动 Magpie 失败，已继续启动游戏：")
			if uacCancelled {
				cleanupUncertainISO()
				return domain.LaunchResult{Launched: false, Reason: domain.LaunchReasonUACCancelled}, nil
			}
			useMagpie = ok
			magpieStartedElevated = ok
			if !ok {
				warmErr = errors.New(warn)
			}

		case integration.NeedsAdminMagpieChoice(probe):
			dlg := integration.BuildAdminMagpieConflictDialog(probe)
			idx, dlgErr := s.c.dialogs.ConfirmChoice("Magpie 超分设置", dlg.Message, dlg.Buttons, dlg.DefaultID, dlg.CancelID)
			if dlgErr != nil {
				useMagpie = false
				warmErr = &integration.IntegrationError{Code: "magpie_dialog_failed", Message: "未能打开 Magpie 确认框，已跳过本次预热：" + dlgErr.Error()}
				break
			}
			choice := integration.ResolveAdminMagpieChoice(probe, idx)
			switch choice {
			case integration.ChoiceCancel:
				cleanupUncertainISO()
				return domain.LaunchResult{Launched: false, Reason: domain.LaunchReasonCancelled}, nil
			case integration.ChoiceSkip:
				useMagpie = false
				appendIntegrationWarning(&integrationWarning, "本次以管理员模式启动，已跳过 Magpie 超分")
			case integration.ChoiceRestart:
				ok, uacCancelled, warn := s.restartMagpieAsAdminWithPreset(ctx, magpiePath, probe, ops, applyPreset)
				if uacCancelled {
					cleanupUncertainISO()
					return domain.LaunchResult{Launched: false, Reason: domain.LaunchReasonUACCancelled}, nil
				}
				useMagpie = ok
				magpieStartedElevated = ok
				if !ok {
					warmErr = errors.New(warn)
				}
			}

		case probe.State == integration.AdminMagpieCompatible && presetNeedsChange:
			if probe.ActiveScaling {
				appendIntegrationWarning(&integrationWarning, "Magpie 正在缩放其他窗口，暂无法重启加载新画质预设")
			} else if probe.MagpiePID > 0 {
				ok, uacCancelled, warn := s.restartMagpieAsAdminWithPreset(ctx, magpiePath, probe, ops, applyPreset)
				if uacCancelled {
					cleanupUncertainISO()
					return domain.LaunchResult{Launched: false, Reason: domain.LaunchReasonUACCancelled}, nil
				}
				useMagpie = ok
				magpieStartedElevated = ok
				if !ok {
					warmErr = errors.New(warn)
				}
			}
		}
	} else if useMagpie && presetNeedsChange {
		warmed, ok, wErr, warn := s.applyNonAdminMagpiePreset(magpiePath, applyPreset)
		magpieWarmed = warmed
		useMagpie = ok
		if wErr != nil {
			warmErr = wErr
		}
		if warn != "" {
			appendIntegrationWarning(&integrationWarning, warn)
		}
	}

	monitorRoot := launcher.MonitorRootForGame(monitorGame)
	baseline := launcher.CaptureBaseline(monitorRoot, s.c.processAdapter())
	notBeforeTicks := currentFileTimeTicks() - 100_000
	if notBeforeTicks < 0 {
		notBeforeTicks = 0
	}

	launchTarget := win32.LaunchTarget
	if s.launchTargetFn != nil {
		launchTarget = s.launchTargetFn
	}
	launched, lErr := launchTarget(win32.LaunchSpec{
		FilePath:         plan.ExecutablePath,
		Arguments:        plan.Arguments,
		WorkingDirectory: plan.WorkingDirectory,
		RunAsAdmin:       plan.RunAsAdmin,
	})
	if lErr != nil {
		cleanupUncertainISO()
		if win32.IsUACCancelled(lErr) {
			return domain.LaunchResult{Launched: false, Reason: domain.LaunchReasonUACCancelled}, nil
		}
		return domain.LaunchResult{
			Launched: false,
			Reason:   domain.LaunchReasonMissingExecutable,
			Details:  lErr.Error(),
		}, nil
	}

	identities, cErr := launcher.ConfirmLaunchObservation(ctx, launched, launcher.ConfirmOptions{
		MonitorRoot:    monitorRoot,
		Baseline:       baseline,
		NotBeforeTicks: notBeforeTicks,
		Adapter:        s.c.processAdapter(),
	})
	if cErr != nil {
		if isoLeaseID != "" {
			s.c.ISO.RetainUncertain(isoLeaseID)
		}
		return domain.LaunchResult{
			Launched:     false,
			Reason:       domain.LaunchReasonISOLaunchUnconfirmed,
			ISODrivePath: isoDrivePath,
			Details:      cErr.Error(),
		}, nil
	}

	sessionID := newUUID()
	startedAt := time.Now().UTC().Format(time.RFC3339Nano)
	if _, sErr := s.c.Sessions.StartSession(ctx, session.StartParams{
		GameID:            game.ID,
		SessionID:         sessionID,
		StartedAt:         startedAt,
		MonitorRoot:       monitorRoot,
		TrackedIdentities: identities,
		TrackPlayTime:     trackPlayTime,
		ISOLeaseID:        isoLeaseID,
	}, true); sErr != nil {
		if isoLeaseID != "" {
			s.c.ISO.RetainUncertain(isoLeaseID)
		}
		return domain.LaunchResult{}, sErr
	}
	if isoLeaseID != "" {
		s.c.ISO.PromoteToSession(isoLeaseID)
	}

	if warmErr != nil {
		s.c.emitter.Emit("session:scalingFailed", magpieStatus(game.ID, sessionID, warmErr))
	} else if useMagpie {
		go func() {
			st := s.scaleSession(game.ID, sessionID, effIntegration, !magpieStartedElevated && !magpieWarmed)
			if st.Code != "scaled" && st.Code != "session_ended" {
				if _, alive := s.c.Sessions.ScalingIdentities(game.ID, sessionID); alive {
					s.c.emitter.Emit("session:scalingFailed", st)
				}
			}
		}()
	}

	s.maybeAutoLaunchLuna(game.ID, &integrationWarning)
	s.maybeAutoAttachTextractor(ctx, identities, &integrationWarning)

	return domain.LaunchResult{
		Launched:           true,
		ISODrivePath:       isoDrivePath,
		SessionID:          sessionID,
		StartedAt:          startedAt,
		Tracked:            trackPlayTime,
		IntegrationWarning: integrationWarning,
	}, nil
}

func (s *SessionService) launchSteamSession(ctx context.Context, game domain.Game, url string, integrationSettings domain.IntegrationSettings) (domain.LaunchResult, error) {
	root, options := steamimport.LocalLaunchTargets(url, game.InstallPath)
	proc := s.c.processAdapter()
	var baseline launcher.Baseline
	if root != "" {
		baseline = launcher.CaptureBaseline(root, proc)
	}
	startTicks := currentFileTimeTicks()
	if err := s.openSteamLaunchURL(url); err != nil {
		return domain.LaunchResult{Reason: domain.LaunchReasonMissingExecutable, Details: "Steam 未能接收启动请求，请确认客户端已安装：" + err.Error()}, nil
	}

	result := domain.LaunchResult{Launched: true}
	s.maybeAutoLaunchLuna(game.ID, &result.IntegrationWarning)

	// Dispatch is not a game start. Only a new, unambiguous, visible game process
	// may enter the regular session journal; never attach to the protocol handler.
	eligible := steamEligibleTargets(root, options, game.LaunchTargetPath)
	if root != "" && baseline.State == "known" && len(eligible) > 0 {
		s.startSteamObservationAsync(game, root, baseline, eligible, startTicks, integrationSettings)
		return result, nil
	}

	result.Recovery = domain.LaunchRecoverySelectLaunchFile
	result.SuggestedWorkingDirectory = root
	result.Details = "已向 Steam 发送启动请求，未确认真实游戏进程，本次不记录时长。"
	return result, nil
}

func steamEligibleTargets(root string, options []string, declared string) map[string]bool {
	eligible := make(map[string]bool)
	declared = strings.TrimSpace(declared)
	if declared != "" {
		// Honor an explicit user-bound target inside the verified Steam install directory
		// without letting auto-scan filename heuristics discard it.
		if root != "" && strings.EqualFold(filepath.Ext(declared), ".exe") {
			if rel, err := filepath.Rel(root, declared); err == nil && filepath.IsLocal(rel) {
				eligible[strings.ToLower(filepath.Clean(declared))] = true
			}
		}
		return eligible
	}
	for _, path := range options {
		if !launcher.ClassifyLaunchCandidate(path).NeedsReview {
			eligible[strings.ToLower(filepath.Clean(path))] = true
		}
	}
	return eligible
}

func (s *SessionService) startSteamObservationAsync(
	game domain.Game,
	root string,
	baseline launcher.Baseline,
	eligible map[string]bool,
	startTicks int64,
	integrationSettings domain.IntegrationSettings,
) {
	baseCtx := s.c.Context()
	obsCtx, cancel := context.WithCancel(baseCtx)
	handle := &steamObserverHandle{cancel: cancel}
	s.steamObserveMu.Lock()
	if s.steamObservers == nil {
		s.steamObservers = make(map[string]*steamObserverHandle)
	}
	if prev := s.steamObservers[game.ID]; prev != nil {
		prev.cancel()
	}
	s.steamObservers[game.ID] = handle
	s.steamObserveMu.Unlock()

	timeout := s.steamObserveTimeout
	if timeout <= 0 {
		timeout = 16 * time.Second
	}
	poll := s.steamObservePoll
	if poll <= 0 {
		poll = 450 * time.Millisecond
	}
	steamRoot := steamimport.DetectSteamPath()
	if s.steamRootFn != nil {
		steamRoot = s.steamRootFn()
	}

	go func() {
		defer func() {
			cancel()
			s.steamObserveMu.Lock()
			if s.steamObservers[game.ID] == handle {
				delete(s.steamObservers, game.ID)
			}
			s.steamObserveMu.Unlock()
		}()

		confirmed := observeSteamGame(obsCtx, s.c.processAdapter(), baseline, eligible, startTicks, steamRoot, timeout, poll)
		if obsCtx.Err() != nil {
			return
		}
		if confirmed.PID == 0 {
			s.c.emitter.Emit("session:steamUnobserved", map[string]any{
				"gameId":                    game.ID,
				"suggestedWorkingDirectory": root,
				"message":                   "已向 Steam 发送启动请求，未确认真实游戏进程，本次不记录时长。",
			})
			return
		}
		if !s.c.Sessions.ReserveLaunch(game.ID) {
			return
		}
		defer s.c.Sessions.ReleaseReservation(game.ID)

		sessionID := newUUID()
		started := time.Now().UTC().Format(time.RFC3339Nano)
		confirmed.ExactOnly = true
		if _, err := s.c.Sessions.StartSession(baseCtx, session.StartParams{
			GameID:            game.ID,
			SessionID:         sessionID,
			StartedAt:         started,
			MonitorRoot:       root,
			TrackedIdentities: []domain.ProcessIdentity{confirmed},
			TrackPlayTime:     true,
		}, true); err != nil {
			s.c.emitter.Emit("session:steamUnobserved", map[string]any{
				"gameId":                    game.ID,
				"suggestedWorkingDirectory": root,
				"message":                   "已启动游戏，但本地会话未能建立，本次不计时：" + err.Error(),
			})
			return
		}
		var attachWarn string
		s.maybeAutoAttachTextractor(baseCtx, []domain.ProcessIdentity{confirmed}, &attachWarn)
		if attachWarn != "" {
			s.c.emitter.Emit("session:scalingFailed", MagpieSessionStatus{
				GameID:    game.ID,
				SessionID: sessionID,
				Code:      "integration_warning",
				Message:   attachWarn,
			})
		}
		if game.MagpieEnabled {
			magpiePath := strings.TrimSpace(integrationSettings.MagpiePath)
			useMagpie := true
			var warmErr error
			if magpiePath == "" || !strings.EqualFold(filepath.Base(magpiePath), "Magpie.exe") {
				useMagpie = false
				warmErr = &integration.IntegrationError{Code: "missing", Message: "请先选择本机实际使用的 Magpie.exe。"}
			} else if info, statErr := s.c.fsAdapter().Stat(magpiePath); errors.Is(statErr, os.ErrNotExist) || (statErr == nil && info.IsDir()) {
				useMagpie = false
				warmErr = &integration.IntegrationError{Code: "missing_file", Message: "原先配置的位置找不到 Magpie.exe：" + magpiePath}
			}
			magpieWarmed := false
			if useMagpie && game.MagpiePresetID != "" {
				var presetWarn string
				var presetNeedsChange bool
				if planRes, checkErr := integration.NeedsMagpiePresetApply(magpiePath, game.MagpiePresetID, nil, ""); checkErr != nil {
					presetWarn = "Magpie 超分方案应用失败：" + checkErr.Error()
				} else {
					presetNeedsChange = planRes.Changed
				}
				if presetNeedsChange {
					applyPreset := func() {
						if _, presetErr := integration.ApplyMagpiePreset(magpiePath, game.MagpiePresetID, nil, ""); presetErr != nil {
							appendIntegrationWarning(&presetWarn, "Magpie 超分方案应用失败："+presetErr.Error())
						}
					}
					var pWarn string
					magpieWarmed, useMagpie, warmErr, pWarn = s.applyNonAdminMagpiePreset(magpiePath, applyPreset)
					if pWarn != "" {
						appendIntegrationWarning(&presetWarn, pWarn)
					}
				}
				if presetWarn != "" {
					if _, live := s.c.Sessions.ScalingIdentities(game.ID, sessionID); live {
						s.c.emitter.Emit("session:scalingFailed", MagpieSessionStatus{
							GameID:    game.ID,
							SessionID: sessionID,
							Code:      "preset_warning",
							Message:   presetWarn,
						})
					}
				}
			}
			if warmErr != nil {
				if _, live := s.c.Sessions.ScalingIdentities(game.ID, sessionID); live {
					s.c.emitter.Emit("session:scalingFailed", magpieStatus(game.ID, sessionID, warmErr))
				}
			} else if useMagpie {
				st := s.scaleSession(game.ID, sessionID, integrationSettings, !magpieWarmed)
				if st.Code != "scaled" && st.Code != "session_ended" {
					if _, live := s.c.Sessions.ScalingIdentities(game.ID, sessionID); live {
						s.c.emitter.Emit("session:scalingFailed", st)
					}
				}
			}
		}
	}()
}

func observeSteamGame(ctx context.Context, proc launcher.ProcessAdapter, baseline launcher.Baseline, eligible map[string]bool, notBefore int64, steamPath string, timeout, pollInterval time.Duration) domain.ProcessIdentity {
	if len(eligible) == 0 {
		return domain.ProcessIdentity{}
	}
	if timeout <= 0 {
		timeout = 16 * time.Second
	}
	if pollInterval <= 0 {
		pollInterval = 450 * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	var prior domain.ProcessIdentity
	for {
		rows, err := proc.Snapshot()
		var candidate domain.ProcessIdentity
		if err == nil {
			for _, p := range rows {
				_, existed := baseline.PIDs[p.PID]
				if p.PID == 0 || p.CreationTime <= 0 || p.CreationTime < notBefore || existed || !eligible[strings.ToLower(filepath.Clean(p.ImagePath))] {
					continue
				}
				if candidate.PID != 0 {
					candidate = domain.ProcessIdentity{}
					break
				}
				candidate = p
			}
			if candidate.PID != 0 && !steamDispatchAncestor(candidate, rows, steamPath) {
				candidate = domain.ProcessIdentity{}
			}
			if candidate.PID != 0 {
				visible, e := proc.WindowOwnerPIDs([]uint32{candidate.PID})
				if e != nil || len(visible) != 1 || visible[0] != candidate.PID {
					candidate = domain.ProcessIdentity{}
				}
			}
		}
		if candidate.PID != 0 && candidate.PID == prior.PID && candidate.CreationTime == prior.CreationTime {
			return candidate
		}
		prior = candidate
		select {
		case <-ctx.Done():
			return domain.ProcessIdentity{}
		case <-ticker.C:
		}
	}
}

// Steam may use a launcher between itself and the game. Validate live parent
// creation times to reject PID reuse and do not treat an independently started
// copy of the same executable as the result of this dispatch.
func steamDispatchAncestor(p domain.ProcessIdentity, rows []domain.ProcessIdentity, steamRoot string) bool {
	if steamRoot == "" {
		return false
	}
	expected := filepath.Join(steamRoot, "steam.exe")
	byPID := make(map[uint32]domain.ProcessIdentity, len(rows))
	for _, row := range rows {
		byPID[row.PID] = row
	}
	for depth := 0; depth < 32; depth++ {
		parent, ok := byPID[p.ParentPID]
		if !ok || parent.PID == 0 || parent.PID == p.PID || parent.CreationTime <= 0 || parent.CreationTime > p.CreationTime {
			return false
		}
		if strings.EqualFold(filepath.Clean(parent.ImagePath), expected) {
			return true
		}
		p = parent
	}
	return false
}

func (s *SessionService) openSteamLaunchURL(rawURL string) error {
	if s.openURLFn != nil {
		return s.openURLFn(rawURL)
	}
	if wailsCtx := s.c.wailsContext(); wailsCtx != nil {
		wailsruntime.BrowserOpenURL(wailsCtx, rawURL)
		return nil
	}
	return exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", rawURL).Start()
}

func appendIntegrationWarning(dst *string, msg string) {
	trimmed := strings.TrimSpace(msg)
	if dst == nil || trimmed == "" {
		return
	}
	if strings.TrimSpace(*dst) == "" {
		*dst = trimmed
		return
	}
	*dst = *dst + "；" + trimmed
}

func (s *SessionService) diagnoseActiveLaunchBlock(game domain.Game) string {
	obs, ok := s.c.Sessions.Observation(game.ID)
	if !ok || obs.State != domain.MonitoringRunning {
		return "游戏正在启动或运行中"
	}
	monitorRoot := launcher.MonitorRootForGame(game)
	if !launcher.IsUsableProcessRoot(monitorRoot) {
		return "游戏正在启动或运行中"
	}
	proc := s.c.processAdapter()
	snap, err := proc.Snapshot()
	if err != nil {
		return "游戏正在启动或运行中"
	}
	prefix := strings.ToLower(strings.TrimRight(filepath.Clean(monitorRoot), `\/`) + `\`)
	var pids []uint32
	for _, p := range snap {
		if p.PID > 0 && p.ImagePath != "" && strings.HasPrefix(strings.ToLower(filepath.Clean(p.ImagePath)), prefix) {
			pids = append(pids, p.PID)
		}
	}
	if len(pids) == 0 {
		return "游戏正在启动或运行中"
	}
	owners, wErr := proc.WindowOwnerPIDs(pids)
	if wErr == nil && len(owners) == 0 {
		return "游戏进程正在后台运行，但暂未检测到可见窗口（老游戏可能缺少兼容模式/DirectX/管理员权限或卡在后台），请在任务管理器结束卡死进程并调整兼容设置后重试"
	}
	return "游戏正在启动或运行中"
}

func (s *SessionService) maybeAutoLaunchLuna(gameID string, integrationWarning *string) {
	if s.c == nil || s.c.Integration == nil {
		return
	}
	settings, err := s.c.Integration.GetTranslatorToolSettings()
	if err != nil {
		appendIntegrationWarning(integrationWarning, "读取翻译工具配置失败，未能自动启动 LunaTranslator："+err.Error())
		return
	}
	if !settings.AutoLaunchLuna {
		return
	}
	if strings.TrimSpace(settings.LunaPath) == "" {
		if s.c.Tools == nil {
			appendIntegrationWarning(integrationWarning, "已开启自动启动 LunaTranslator，但尚未配置 LunaTranslator.exe 路径")
			return
		}
		st, stErr := s.c.Tools.Status(domain.ToolLunaTranslator)
		if stErr != nil || st.Status != "available" || st.ExecutablePath == nil || strings.TrimSpace(*st.ExecutablePath) == "" {
			appendIntegrationWarning(integrationWarning, "已开启自动启动 LunaTranslator，但尚未安装或配置 LunaTranslator.exe 路径")
			return
		}
	}
	if _, err := s.c.Integration.LaunchLunaForGame(gameID); err != nil {
		appendIntegrationWarning(integrationWarning, "自动启动 LunaTranslator 失败："+err.Error())
	}
}

func (s *SessionService) maybeAutoAttachTextractor(ctx context.Context, identities []domain.ProcessIdentity, integrationWarning *string) {
	if s.c == nil || s.c.Integration == nil {
		return
	}
	settings, err := s.c.Integration.GetTranslatorToolSettings()
	if err != nil {
		appendIntegrationWarning(integrationWarning, "读取翻译工具配置失败，未能自动附加 TextractorCLI："+err.Error())
		return
	}
	if !settings.AutoAttachTextractor {
		return
	}
	if strings.TrimSpace(settings.TextractorPath) == "" {
		appendIntegrationWarning(integrationWarning, "已开启自动附加 TextractorCLI，但尚未配置 TextractorCLI.exe 路径")
		return
	}
	if len(identities) == 0 || identities[0].PID == 0 {
		appendIntegrationWarning(integrationWarning, "已开启自动附加 TextractorCLI，但未能识别游戏进程 PID")
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	launchFn := s.launchTextractorFn
	if launchFn == nil {
		launchFn = integration.LaunchTextractorCLI
	}
	cmd, err := launchFn(ctx, settings.TextractorPath, identities[0].PID, "")
	if err != nil {
		if cmd != nil && cmd.Process != nil {
			_ = cmd.Process.Kill()
			go func(c *exec.Cmd) { _ = c.Wait() }(cmd)
		}
		appendIntegrationWarning(integrationWarning, "自动附加 TextractorCLI 失败："+err.Error())
		return
	}
	if cmd != nil {
		go func(c *exec.Cmd) { _ = c.Wait() }(cmd)
	}
}

func (s *SessionService) adminOps() adminMagpieOps {
	ops := adminMagpieOps{
		inspect: func(magpiePath string) integration.AdminMagpieProbe {
			return integration.InspectMagpieForAdminLaunch(magpiePath, nil)
		},
		closeWindow: win32.CloseProcessMainWindows,
		launchAdmin: win32.LaunchTarget,
		waitReady:   integration.WaitForMagpieReady,
	}
	if s.adminOpsOverride != nil {
		if s.adminOpsOverride.inspect != nil {
			ops.inspect = s.adminOpsOverride.inspect
		}
		if s.adminOpsOverride.closeWindow != nil {
			ops.closeWindow = s.adminOpsOverride.closeWindow
		}
		if s.adminOpsOverride.launchAdmin != nil {
			ops.launchAdmin = s.adminOpsOverride.launchAdmin
		}
		if s.adminOpsOverride.waitReady != nil {
			ops.waitReady = s.adminOpsOverride.waitReady
		}
	}
	return ops
}

func (s *SessionService) restartMagpieAsAdmin(
	ctx context.Context,
	magpiePath string,
	probe integration.AdminMagpieProbe,
	ops adminMagpieOps,
) (useMagpie, uacCancelled bool, warning string) {
	return s.restartMagpieAsAdminWithPreset(ctx, magpiePath, probe, ops, nil)
}

func (s *SessionService) restartMagpieAsAdminWithPreset(
	ctx context.Context,
	magpiePath string,
	probe integration.AdminMagpieProbe,
	ops adminMagpieOps,
	afterClose func(),
) (useMagpie, uacCancelled bool, warning string) {
	if probe.MagpiePID == 0 {
		return false, false, "无法确认当前运行的 Magpie 实例，本次以管理员模式启动并跳过超分"
	}
	if err := ops.closeWindow(probe.MagpiePID, 8*time.Second); err != nil {
		return false, false, "未能正常关闭旧版 Magpie 实例，为保护其他窗口已跳过超分：" + err.Error()
	}
	if afterClose != nil {
		afterClose()
	}
	return s.startElevatedMagpie(ctx, magpiePath, ops, "以管理员权限重启 Magpie 失败，已继续启动游戏：")
}

func (s *SessionService) startElevatedMagpie(
	ctx context.Context,
	magpiePath string,
	ops adminMagpieOps,
	errPrefix string,
) (useMagpie, uacCancelled bool, warning string) {
	info, err := ops.launchAdmin(win32.LaunchSpec{
		FilePath:         magpiePath,
		Arguments:        "-t",
		WorkingDirectory: filepath.Dir(magpiePath),
		RunAsAdmin:       true,
		HideWindow:       true,
	})
	if err != nil {
		if win32.IsUACCancelled(err) {
			return false, true, ""
		}
		return false, false, errPrefix + err.Error()
	}
	if err := ops.waitReady(ctx, magpiePath, info.ProcessID); err != nil {
		return false, false, errPrefix + err.Error()
	}
	return true, false, ""
}

func (s *SessionService) resolveIntegrationSettings(stored domain.IntegrationSettings, override *domain.IntegrationSettings) domain.IntegrationSettings {
	eff := stored
	if override != nil {
		if strings.TrimSpace(override.LocaleEmulatorPath) != "" {
			eff.LocaleEmulatorPath = strings.TrimSpace(override.LocaleEmulatorPath)
		}
		if strings.TrimSpace(override.MagpiePath) != "" {
			eff.MagpiePath = strings.TrimSpace(override.MagpiePath)
		}
		if override.MagpieEnabled {
			eff.MagpieEnabled = true
		}
	}
	if strings.TrimSpace(eff.LocaleEmulatorPath) == "" && s.c.Tools != nil {
		if st, err := s.c.Tools.Status(domain.ToolLocaleEmulator); err == nil && st.Status == "available" && st.ExecutablePath != nil {
			eff.LocaleEmulatorPath = *st.ExecutablePath
		}
	}
	if strings.TrimSpace(eff.MagpiePath) == "" && s.c.Tools != nil {
		if st, err := s.c.Tools.Status(domain.ToolMagpie); err == nil && st.Status == "available" && st.ExecutablePath != nil {
			eff.MagpiePath = *st.ExecutablePath
		}
	}
	return eff
}

func currentFileTimeTicks() int64 {
	var ft windows.Filetime
	windows.GetSystemTimeAsFileTime(&ft)
	return win32.FileTimeToTicks(ft)
}

// GetActiveSessions returns live observations for all running/frozen sessions.
func (s *SessionService) GetActiveSessions() []domain.SessionObservation {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return []domain.SessionObservation{}
	}
	games, err := repo.ListGames(s.c.Context())
	if err != nil {
		return []domain.SessionObservation{}
	}
	out := make([]domain.SessionObservation, 0)
	for _, g := range games {
		if obs, ok := s.c.Sessions.Observation(g.ID); ok {
			out = append(out, obs)
		}
	}
	return out
}

// ForceEndSession ends a frozen or running session at its last confirmed monotonic reading.
func (s *SessionService) ForceEndSession(sessionId string) error {
	return s.c.Sessions.ForceEndSession(s.c.Context(), sessionId)
}

func (s *SessionService) applyNonAdminMagpiePreset(magpiePath string, applyPreset func()) (magpieWarmed, useMagpie bool, warmErr error, warning string) {
	useMagpie = true
	ops := s.adminOps()
	probe := ops.inspect(magpiePath)
	if probe.MagpiePID > 0 {
		if probe.ActiveScaling {
			return false, true, nil, "Magpie 正在缩放其他窗口，暂无法重启加载新画质预设"
		}
		hasCustomClose := s.adminOpsOverride != nil && s.adminOpsOverride.closeWindow != nil
		closeWait := 1200 * time.Millisecond
		if hasCustomClose {
			closeWait = 8 * time.Second
		}
		closeErr := ops.closeWindow(probe.MagpiePID, closeWait)
		if closeErr != nil && !hasCustomClose {
			// Tray-only `Magpie.exe -t` has no visible top-level window and ignores WM_CLOSE;
			// terminate only the verified idle Magpie process so the new preset takes effect cleanly.
			closeErr = win32.TerminateProcessByName(probe.MagpiePID, "Magpie.exe", 2*time.Second)
		}
		if closeErr != nil {
			return false, true, nil, "未能正常关闭旧版 Magpie 实例以加载新画质预设：" + closeErr.Error()
		}
		// Write config.json ONLY after old Magpie exited so its shutdown cannot overwrite it,
		// then restart Magpie before launching the game to preserve preset hot-reload ordering.
		applyPreset()
		if _, _, startErr := integration.EnsureMagpieRunning(magpiePath, nil, s.c.MagpieBridge); startErr != nil {
			return false, false, startErr, ""
		}
		return true, true, nil, ""
	}
	applyPreset()
	return false, true, nil, ""
}

// RetrySessionSave retries finalizing an unpersisted session via SessionManager.FinishSessionWithStatus,
// preserving its original frozen completion timestamps, cleaning journal, releasing ISO, and emitting session:ended.
func (s *SessionService) RetrySessionSave(sessionId string) (RetrySessionSaveResult, error) {
	if _, bErr := s.c.requireRepo(); bErr != nil {
		return RetrySessionSaveResult{OK: false}, bErr
	}
	trimmed := strings.TrimSpace(sessionId)
	if trimmed == "" {
		return RetrySessionSaveResult{OK: false}, domain.NewError(domain.ErrValidation, "会话 ID 不能为空")
	}
	started, err := s.c.Sessions.FinishSessionWithStatus(s.c.Context(), trimmed)
	if err != nil {
		return RetrySessionSaveResult{OK: false}, err
	}
	if !started {
		return RetrySessionSaveResult{OK: false}, domain.NewError(domain.ErrNotFound, "未找到待保存的活动会话或该会话正在保存中："+trimmed)
	}
	s.c.saveFailMu.Lock()
	delete(s.c.failedSaves, trimmed)
	s.c.saveFailMu.Unlock()
	return RetrySessionSaveResult{OK: true}, nil
}

// ApplyPlayTimeAdjustment sets or clears a manual play-time correction on a stopped game.
func (s *SessionService) ApplyPlayTimeAdjustment(payload PlayTimeAdjustmentPayload) (storage.PlayTimeAdjustmentResult, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return storage.PlayTimeAdjustmentResult{}, bErr
	}
	return repo.ApplyPlayTimeAdjustment(s.c.Context(), payload.GameID, payload.TargetSeconds, payload.Clear, time.Now())
}
