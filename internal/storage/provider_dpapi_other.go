//go:build !windows

package storage

import "errors"

func protectProvider(string) (string, error) {
	return "", errors.New("Windows DPAPI unavailable")
}

func unprotectProvider(string) (string, error) {
	return "", errors.New("Windows DPAPI unavailable")
}
