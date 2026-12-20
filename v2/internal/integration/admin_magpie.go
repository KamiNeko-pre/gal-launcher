package integration

import (
	"path/filepath"
	"strings"

	"gal-launcher-v2/internal/win32"
)

// AdminMagpieState classifies running Magpie compatibility with an elevated (UAC) game launch.
type AdminMagpieState string

const (
	AdminMagpieNone         AdminMagpieState = "none"
	AdminMagpieCompatible   AdminMagpieState = "compatible"
	AdminMagpieIncompatible AdminMagpieState = "incompatible"
	AdminMagpieUnknown      AdminMagpieState = "unknown"
)

// AdminMagpieProbe summarizes read-only inspection of running Magpie instances and integrity levels.
type AdminMagpieProbe struct {
	State               AdminMagpieState `json:"state"`
	ActiveScaling       bool             `json:"activeScaling"`
	MagpiePID           uint32           `json:"magpieProcessId,omitempty"`
	MagpieIntegrity     uint32           `json:"magpieIntegrity,omitempty"`
	ControllerIntegrity uint32           `json:"controllerIntegrity,omitempty"`
	Reason              string           `json:"reason,omitempty"`
}

// ConflictDialog describes the user choices presented when launching an elevated game with Magpie.
type ConflictDialog struct {
	Message   string   `json:"message"`
	Buttons   []string `json:"buttons"`
	CancelID  int      `json:"cancelId"`
	DefaultID int      `json:"defaultId"`
}

// AdminMagpieChoice represents the resolved user or automatic decision.
type AdminMagpieChoice string

const (
	ChoiceIntegrated AdminMagpieChoice = "integrated"
	ChoiceRestart    AdminMagpieChoice = "restart"
	ChoiceSkip       AdminMagpieChoice = "skip"
	ChoiceCancel     AdminMagpieChoice = "cancel"
)

// NeedsAdminMagpieChoice reports whether user intervention is required before launching
// an elevated game alongside Magpie.
func NeedsAdminMagpieChoice(probe AdminMagpieProbe) bool {
	return probe.State != AdminMagpieNone && probe.State != AdminMagpieCompatible
}

// BuildAdminMagpieConflictDialog constructs clear choices without offering a restart
// when Magpie is actively scaling another window.
func BuildAdminMagpieConflictDialog(probe AdminMagpieProbe) ConflictDialog {
	reason := strings.TrimSpace(probe.Reason)
	if reason == "" {
		reason = "Magpie 当前实例无法与管理员游戏联动"
	}
	if probe.ActiveScaling {
		return ConflictDialog{
			Message:   reason + "。Magpie 正在缩放其他窗口，不能重启它。可以本次不启用超分，或取消启动。",
			Buttons:   []string{"本次不超分", "取消启动"},
			CancelID:  1,
			DefaultID: 1,
		}
	}
	return ConflictDialog{
		Message: reason + "。请选择如何处理这次启动。\n\n“本次不超分”只对当前启动有效，不会更改游戏保存的设置。",
		Buttons:   []string{"重启 Magpie 并启动", "本次不超分", "取消启动"},
		CancelID:  2,
		DefaultID: 2,
	}
}

// ResolveAdminMagpieChoice maps the user's dialog button index to a deterministic launch action.
func ResolveAdminMagpieChoice(probe AdminMagpieProbe, response int) AdminMagpieChoice {
	if !NeedsAdminMagpieChoice(probe) {
		return ChoiceIntegrated
	}
	dialog := BuildAdminMagpieConflictDialog(probe)
	if len(dialog.Buttons) == 3 {
		switch response {
		case 0:
			return ChoiceRestart
		case 1:
			return ChoiceSkip
		default:
			return ChoiceCancel
		}
	}
	if response == 0 {
		return ChoiceSkip
	}
	return ChoiceCancel
}

// InspectMagpieForAdminLaunch performs read-only Win32 integrity and scaling checks for Magpie.
func InspectMagpieForAdminLaunch(magpiePath string, fsAdapter FSAdapter) AdminMagpieProbe {
	val := ValidateMagpiePath(magpiePath, fsAdapter)
	if !val.OK {
		return AdminMagpieProbe{State: AdminMagpieUnknown, Reason: val.Message}
	}
	snap, err := win32.ProcessSnapshot()
	if err != nil {
		return AdminMagpieProbe{State: AdminMagpieUnknown, Reason: "无法读取进程列表以确认 Magpie 状态"}
	}
	expected, _ := filepath.Abs(val.Path)
	var allMagpie []uint32
	var matchingPIDs []uint32
	for _, p := range snap {
		if p.ImagePath != "" && strings.EqualFold(filepath.Base(p.ImagePath), "Magpie.exe") {
			allMagpie = append(allMagpie, p.PID)
			if absImg, absErr := filepath.Abs(p.ImagePath); absErr == nil && strings.EqualFold(absImg, expected) {
				matchingPIDs = append(matchingPIDs, p.PID)
			}
		}
	}

	_, _, activeScaling := win32.FindMagpieScalingWindow()
	ctrlIntegrity, _ := win32.ProcessIntegrityLevel(0)

	if len(allMagpie) > 0 && len(matchingPIDs) == 0 {
		return AdminMagpieProbe{
			State:               AdminMagpieIncompatible,
			ActiveScaling:       activeScaling,
			ControllerIntegrity: ctrlIntegrity,
			Reason:              "另一份 Magpie 正在运行，或无法确认现有实例的路径",
		}
	}
	if len(matchingPIDs) == 0 {
		return AdminMagpieProbe{
			State:               AdminMagpieNone,
			ActiveScaling:       activeScaling,
			ControllerIntegrity: ctrlIntegrity,
			Reason:              "Magpie 未运行，将在管理员辅助流程中启动",
		}
	}

	magpieIntegrity, err := win32.ProcessIntegrityLevel(matchingPIDs[0])
	if err != nil {
		return AdminMagpieProbe{
			State:               AdminMagpieUnknown,
			ActiveScaling:       activeScaling,
			MagpiePID:           matchingPIDs[0],
			ControllerIntegrity: ctrlIntegrity,
			Reason:              "无法读取 Magpie 当前权限级别",
		}
	}
	if !win32.IsHighIntegrity(magpieIntegrity) {
		return AdminMagpieProbe{
			State:               AdminMagpieIncompatible,
			ActiveScaling:       activeScaling,
			MagpiePID:           matchingPIDs[0],
			MagpieIntegrity:     magpieIntegrity,
			ControllerIntegrity: ctrlIntegrity,
			Reason:              "Magpie 当前权限低于管理员游戏",
		}
	}
	return AdminMagpieProbe{
		State:               AdminMagpieCompatible,
		ActiveScaling:       activeScaling,
		MagpiePID:           matchingPIDs[0],
		MagpieIntegrity:     magpieIntegrity,
		ControllerIntegrity: ctrlIntegrity,
		Reason:              "已运行的 Magpie 具有足够权限，可以复用",
	}
}
