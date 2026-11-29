package errors

import (
	stderrors "errors"
	"testing"
)

func TestNew(t *testing.T) {
	err := New(1001)
	if err.Code != 1001 {
		t.Errorf("expected code 1001, got %d", err.Code)
	}
}

func TestWrap(t *testing.T) {
	inner := stderrors.New("db timeout")
	err := Wrap(5001, inner)
	if !stderrors.Is(err, inner) {
		t.Error("Unwrap should return inner error")
	}
}

func TestWrapNil(t *testing.T) {
	err := Wrap(5001, nil)
	if err != nil {
		t.Error("Wrap(nil) should return nil")
	}
}

func TestCodeOf(t *testing.T) {
	err := New(2001)
	if code := CodeOf(err, 0); code != 2001 {
		t.Errorf("expected 2001, got %d", code)
	}

	plain := stderrors.New("plain")
	if code := CodeOf(plain, 9999); code != 9999 {
		t.Errorf("expected fallback 9999, got %d", code)
	}
}
