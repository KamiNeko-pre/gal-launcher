package app

import (
	"errors"
	"slices"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/integration"
	"gal-launcher-v2/internal/session"
)

// MagpieSessionStatus describes scaling only. It never implies the game failed to launch.
type MagpieSessionStatus struct {
	GameID    string `json:"gameId"`
	SessionID string `json:"sessionId"`
	Code      string `json:"code"`
	Message   string `json:"message"`
}

func magpieStatus(gameID, sessionID string, err error) MagpieSessionStatus {
	st := MagpieSessionStatus{GameID: gameID, SessionID: sessionID, Code: "scaled"}
	if err != nil {
		st.Code, st.Message = "scaling_failed", err.Error()
		var named *integration.IntegrationError
		if errors.As(err, &named) {
			st.Code = named.Code
		}
	}
	return st
}

func (s *SessionService) scalingPIDs(gameID, sessionID string) ([]uint32, error) {
	known, ok := s.c.Sessions.ScalingIdentities(gameID, sessionID)
	if !ok {
		return nil, &integration.IntegrationError{Code: "session_ended", Message: "这次游戏会话已经结束。"}
	}
	table, err := s.c.processAdapter().Snapshot()
	sel := session.SelectSessionProcesses(known, table, err)
	if sel.State != session.ObservationKnown || len(sel.LivePIDs) == 0 {
		return nil, &integration.IntegrationError{Code: "identity_unavailable", Message: "暂时无法核对这次启动的游戏进程，未向任何窗口发送指令。请等游戏窗口出现后重试。"}
	}
	return sel.LivePIDs, nil
}

func (s *SessionService) scaleSession(gameID, sessionID string, cfg domain.IntegrationSettings, warm bool) MagpieSessionStatus {
	finish := func(err error) MagpieSessionStatus { return magpieStatus(gameID, sessionID, err) }
	if !s.scalingMu.TryLock() {
		return finish(&integration.IntegrationError{Code: "scaling_busy", Message: "启动器正在处理另一条超分请求。请稍后重试。"})
	}
	defer s.scalingMu.Unlock()
	pids, err := s.scalingPIDs(gameID, sessionID)
	if err != nil {
		return finish(err)
	}
	if s.c.MagpieBridge == nil {
		return finish(&integration.IntegrationError{Code: "bridge_unavailable", Message: "本次运行没有可用的 Windows 超分组件。"})
	}
	if warm {
		if _, _, err = integration.EnsureMagpieRunning(cfg.MagpiePath, nil, s.c.MagpieBridge); err != nil {
			return finish(err)
		}
	}
	cfg.MagpieEnabled = true
	guard := func(pid uint32) error {
		live, err := s.scalingPIDs(gameID, sessionID)
		if err != nil {
			return err
		}
		if !slices.Contains(live, pid) {
			return &integration.IntegrationError{Code: "identity_unavailable", Message: "窗口不再属于这次游戏会话，已停止超分请求。"}
		}
		return nil
	}
	bridge := integration.GuardScalingTarget(s.c.MagpieBridge, guard)
	_, err = integration.PrepareMagpieScalingForPIDs(s.c.Context(), pids, cfg, bridge)
	return finish(err)
}

// RetryMagpieScaling only addresses a live session. No game launch, preset restart,
// UAC request, or process termination is performed by this recovery action.
func (s *SessionService) RetryMagpieScaling(gameID, sessionID string) (MagpieSessionStatus, error) {
	repo, err := s.c.requireRepo()
	if err != nil {
		return MagpieSessionStatus{}, err
	}
	prefs, readErr := repo.GetMachinePreferences(s.c.Context())
	if readErr != nil {
		return MagpieSessionStatus{}, readErr
	}
	cfg := s.resolveIntegrationSettings(prefs.Integration, nil)
	return s.scaleSession(gameID, sessionID, cfg, true), nil
}
