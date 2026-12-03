package gqlcore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"testing"

	"github.com/syssam/velox"
)

// nilPtrError is a pointer error whose nil value is passed over.
type nilPtrError struct{}

func (*nilPtrError) Error() string { return "nil" }

// TestInternalLeaves: the walk collects the internal leaves through wraps
// and joins, stops at a coded error and at velox's shown errors, and passes
// over a nil pointer.
func TestInternalLeaves(t *testing.T) {
	all := func(error) bool { return true }
	coded := &Error{Code: "BAD_USER_INPUT", Msg: "m", Err: io.EOF}
	var np *nilPtrError
	err := errors.Join(
		fmt.Errorf("wrap: %w", io.EOF),
		coded,
		&velox.PolicyError{Err: io.ErrUnexpectedEOF},
		error(np),
		&Error{Msg: "uncoded", Err: context.Canceled},
	)
	got := InternalLeaves(err, nil, all)
	if want := []error{io.EOF, context.Canceled}; !slices.Equal(got, want) {
		t.Errorf("InternalLeaves = %v, want %v", got, want)
	}
	if got := InternalLeaves(io.EOF, nil, func(error) bool { return false }); len(got) != 0 {
		t.Errorf("InternalLeaves with nothing internal = %v, want none", got)
	}
	if got := InternalLeaves(nil, nil, all); len(got) != 0 {
		t.Errorf("InternalLeaves(nil) = %v, want none", got)
	}
}

// TestCanceledOnly: true only for a non-empty set of cancellations.
func TestCanceledOnly(t *testing.T) {
	for _, c := range []struct {
		leaves []error
		want   bool
	}{
		{nil, false},
		{[]error{context.Canceled, fmt.Errorf("x: %w", context.Canceled)}, true},
		{[]error{context.Canceled, io.EOF}, false},
	} {
		if got := CanceledOnly(c.leaves); got != c.want {
			t.Errorf("CanceledOnly(%v) = %v, want %v", c.leaves, got, c.want)
		}
	}
}
