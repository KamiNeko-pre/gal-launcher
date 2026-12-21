package integration

import "context"

type guardedScalingBridge struct {
	MagpieBridge
	check func(uint32) error
}

// GuardScalingTarget rechecks session ownership after the window wait and, for
// the native bridge, immediately before each actual scaling hotkey.
func GuardScalingTarget(b MagpieBridge, check func(uint32) error) MagpieBridge {
	return guardedScalingBridge{MagpieBridge: b, check: check}
}

func (b guardedScalingBridge) InvokeScaling(ctx context.Context, path string, pid uint32) (ScalingResult, error) {
	if err := b.check(pid); err != nil {
		return ScalingResult{}, err
	}
	if native, ok := b.MagpieBridge.(interface {
		invokeScaling(context.Context, string, uint32, func(uint32) error) (ScalingResult, error)
	}); ok {
		return native.invokeScaling(ctx, path, pid, b.check)
	}
	return b.MagpieBridge.InvokeScaling(ctx, path, pid)
}
