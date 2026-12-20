package integration

import (
	"errors"
	"fmt"
	"testing"

	"golang.org/x/sys/windows"
)

func TestEvaluateMagpieIntegrityCompatibility(t *testing.T) {
	const (
		mediumRID uint32 = 0x2000
		highRID   uint32 = 0x3000
	)
	accessDenied := fmt.Errorf("OpenProcessToken: %w", windows.ERROR_ACCESS_DENIED)
	otherErr := errors.New("process exited")

	tests := []struct {
		name      string
		ctrlInt   uint32
		ctrlErr   error
		gameInt   uint32
		gameErr   error
		magpieInt uint32
		magpieErr error
		wantCode  string
	}{
		{
			name:      "standard launcher + standard magpie + elevated game returns magpie_integrity_low",
			ctrlInt:   mediumRID,
			gameErr:   accessDenied,
			magpieInt: mediumRID,
			wantCode:  "magpie_integrity_low",
		},
		{
			name:      "standard launcher + elevated magpie + elevated game returns launcher_integrity_low",
			ctrlInt:   mediumRID,
			gameErr:   accessDenied,
			magpieErr: accessDenied,
			wantCode:  "launcher_integrity_low",
		},
		{
			name:      "elevated launcher + standard magpie + elevated game returns magpie_integrity_low",
			ctrlInt:   highRID,
			gameInt:   highRID,
			magpieInt: mediumRID,
			wantCode:  "magpie_integrity_low",
		},
		{
			name:      "standard launcher + readable high magpie returns launcher_integrity_low",
			ctrlInt:   mediumRID,
			gameInt:   mediumRID,
			magpieInt: highRID,
			wantCode:  "launcher_integrity_low",
		},
		{
			name:      "elevated launcher getting access denied on game fails closed as integrity_unknown",
			ctrlInt:   highRID,
			gameErr:   accessDenied,
			magpieInt: highRID,
			wantCode:  "integrity_unknown",
		},
		{
			name:      "non-access-denied failure fails closed as integrity_unknown",
			ctrlInt:   mediumRID,
			gameErr:   otherErr,
			magpieInt: mediumRID,
			wantCode:  "integrity_unknown",
		},
		{
			name:      "matching medium integrity levels succeed",
			ctrlInt:   mediumRID,
			gameInt:   mediumRID,
			magpieInt: mediumRID,
			wantCode:  "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := evaluateMagpieIntegrity(tc.ctrlInt, tc.ctrlErr, tc.gameInt, tc.gameErr, tc.magpieInt, tc.magpieErr)
			if tc.wantCode == "" {
				if err != nil {
					t.Fatalf("expected nil, got %v", err)
				}
				return
			}
			var ie *IntegrationError
			if !errors.As(err, &ie) || ie.Code != tc.wantCode {
				t.Fatalf("expected IntegrationError code %q, got %v", tc.wantCode, err)
			}
		})
	}
}
