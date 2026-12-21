package iso

import (
	"context"
	"errors"
	"io/fs"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
)

// Regression: BeforeQuit disposes pending retry timers right after collecting PendingLeaseIDs so
// a late retry timer firing during shutdown waits cannot race BeforeQuit's guarded unmount.
func TestISOBeforeQuitDisposesRetryTimersBeforeWaitLoop(t *testing.T) {
	backend := &fakeVirtDisk{
		dismountErrs: []error{errors.New("volume is busy")},
	}
	var ft *fakeTimer
	lm := NewLifecycleManager(LifecycleConfig{
		Mounts: NewMountManager(backend, func(string) (fs.FileInfo, error) { return fakeFileInfo{}, nil }),
		AfterFunc: func(_ time.Duration, fn func()) TimerHandle {
			ft = &fakeTimer{fn: fn}
			return ft
		},
		ShutdownWait: 10 * time.Millisecond,
		ShutdownTry:  3,
	})
	m, err := lm.Mounts().Mount(`D:\Games\race.iso`, domain.ISOPurposeGame)
	if err != nil {
		t.Fatal(err)
	}
	if res := lm.Release(m.LeaseID); !res.RetryScheduled || ft == nil {
		t.Fatalf("expected retry timer scheduled, got %+v", res)
	}
	backend.dismountErrs = []error{errors.New("still busy"), nil}
	quitOutcomes := lm.BeforeQuit(context.Background())
	if !ft.cancelled || !quitOutcomes[m.LeaseID].Released {
		t.Fatalf("expected retry timer disposed and BeforeQuit release=true, cancelled=%v outcomes=%+v", ft.cancelled, quitOutcomes)
	}
	callsAfterQuit := backend.dismountCall
	ft.fn() // Simulate a timer callback that raced just before Stop took effect.
	if backend.dismountCall != callsAfterQuit {
		t.Fatalf("disposed retry timer must not dismount after BeforeQuit disposed it: calls %d -> %d", callsAfterQuit, backend.dismountCall)
	}
}
