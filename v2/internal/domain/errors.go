package domain

import (
	"errors"
	"fmt"
)

// ErrorCode identifies structured domain errors surfaced across storage, media,
// launcher, session, and network boundaries.
type ErrorCode string

const (
	ErrLibraryUnreadable   ErrorCode = "LIBRARY_UNREADABLE"
	ErrLibraryCorrupt      ErrorCode = "LIBRARY_CORRUPT"
	ErrLibraryInvalidShape ErrorCode = "LIBRARY_INVALID_SHAPE"
	ErrFutureVersion       ErrorCode = "FUTURE_VERSION"
	ErrLibraryWriteFailed  ErrorCode = "LIBRARY_WRITE_FAILED"
	ErrTrashUnreadable     ErrorCode = "TRASH_UNREADABLE"
	ErrJournalUnreadable   ErrorCode = "JOURNAL_UNREADABLE"
	ErrPrefsUnreadable     ErrorCode = "PREFS_UNREADABLE"
	ErrNotFound            ErrorCode = "NOT_FOUND"
	ErrConflict            ErrorCode = "CONFLICT"
	ErrValidation          ErrorCode = "VALIDATION"
	ErrGameRunning         ErrorCode = "GAME_RUNNING"
	ErrOutOfRange          ErrorCode = "OUT_OF_RANGE"
	ErrInvalidTarget       ErrorCode = "INVALID_TARGET"
	ErrIO                  ErrorCode = "IO_ERROR"
	ErrCancelled           ErrorCode = "CANCELLED"
	ErrNetwork             ErrorCode = "NETWORK_ERROR"
	ErrRateLimited         ErrorCode = "RATE_LIMITED"
	ErrParseError          ErrorCode = "PARSE_ERROR"
	ErrNoMatch             ErrorCode = "NO_MATCH"
	ErrUnsupportedFormat   ErrorCode = "UNSUPPORTED_FORMAT"
	ErrPathInvalid         ErrorCode = "PATH_INVALID"
)

// DomainError carries a machine-readable code, a human-friendly message, and
// optional recovery metadata (such as original path and preserved raw bytes
// when a legacy file is corrupt and must never be overwritten).
type DomainError struct {
	Code           ErrorCode `json:"code"`
	Kind           string    `json:"kind,omitempty"`
	Message        string    `json:"message"`
	Path           string    `json:"path,omitempty"`
	Version        int       `json:"version,omitempty"`
	PreservedBytes []byte    `json:"-"`
	Cause          error     `json:"-"`
}

func (e *DomainError) Error() string {
	if e == nil {
		return ""
	}
	tag := "ERR:" + string(e.Code)
	if e.Kind != "" {
		tag = tag + ":" + e.Kind
	}
	if e.Path != "" {
		return fmt.Sprintf("[%s] %s (%s)", tag, e.Message, e.Path)
	}
	return fmt.Sprintf("[%s] %s", tag, e.Message)
}

func (e *DomainError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// NewError constructs a DomainError with the given code and message.
func NewError(code ErrorCode, message string) *DomainError {
	return &DomainError{Code: code, Message: message}
}

// WrapError wraps an underlying error with a structured DomainError.
func WrapError(code ErrorCode, kind, message, path string, cause error) *DomainError {
	return &DomainError{
		Code:    code,
		Kind:    kind,
		Message: message,
		Path:    path,
		Cause:   cause,
	}
}

// ErrorCodeOf extracts the ErrorCode from err if it is or wraps a *DomainError.
func ErrorCodeOf(err error) (ErrorCode, bool) {
	var de *DomainError
	if errors.As(err, &de) && de != nil {
		return de.Code, true
	}
	return "", false
}
