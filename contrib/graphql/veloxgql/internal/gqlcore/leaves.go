package gqlcore

import (
	"context"

	"github.com/syssam/velox"
)

// InternalLeaves appends to out the internal leaves of err's tree: the
// errors that end a branch, through wraps and joins, and for which internal
// reports true. A client is not shown them, so they are logged. The tree is
// not searched below an error whose wrapped errors are known and never
// shown: one of veloxgql's coded errors (what it wraps, as
// veloxgql.ErrBadCursor, is there for errors.Is), and velox's policy,
// validation, constraint and edge errors. An application's coded error is
// searched, so one that wraps a driver's error is logged. A nil pointer is
// passed over, as Walk does.
func InternalLeaves(err error, out []error, internal func(error) bool) []error {
	if err == nil || NilPointer(err) {
		return out
	}
	switch e := err.(type) { //nolint:errorlint // each node of the walk is judged by its own type
	case *Error:
		if e.Code != "" {
			return out
		}
	case *velox.PolicyError, *velox.ValidationError, *velox.ConstraintError, *velox.EdgeError:
		return out
	}
	switch u := err.(type) { //nolint:errorlint // the walk descends through each wrapper itself
	case interface{ Unwrap() []error }:
		for _, e := range u.Unwrap() {
			out = InternalLeaves(e, out, internal)
		}
		return out
	case interface{ Unwrap() error }:
		if next := u.Unwrap(); next != nil {
			return InternalLeaves(next, out, internal)
		}
	}
	if internal(err) {
		out = append(out, err)
	}
	return out
}

// CanceledOnly reports whether leaves, an error's internal leaves, are all
// the cancellation of a context: the error is only the cancellation.
func CanceledOnly(leaves []error) bool {
	for _, l := range leaves {
		if !Is(l, context.Canceled) {
			return false
		}
	}
	return len(leaves) > 0
}
