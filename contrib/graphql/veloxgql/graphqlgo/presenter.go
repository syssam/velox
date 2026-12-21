package graphqlgo

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/syssam/graphql-go"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/syssam/velox/contrib/graphql/veloxgql"
	"github.com/syssam/velox/contrib/graphql/veloxgql/internal/gqlcore"
)

// ErrorPresenter is a graphql-go error presenter for
// graphql.WithErrorPresenter. It shows a client only what is safe, with a
// code; it logs everything else with log and shows "internal error". A nil
// log logs with slog.ErrorContext, at level error, the message "veloxgql:
// internal error" with the attributes path (graphql.PathFrom(ctx)), the
// operation's name when it has one, and err.
//
// What a client sees, by the first that applies, as gqlgenx.ErrorPresenter
// shows it:
//   - A *graphql.Error, not wrapped: graphql-go's own (a parse or
//     validation error, a limit, OPERATION_TIMEOUT) or the application's,
//     as graphql.DefaultErrorPresenter shows it: its message, its
//     extensions and the extensions of what it wraps.
//   - An error that holds a *graphql.Error or a *gqlerror.Error that wraps
//     no error, and no coded error: that error, as
//     graphql.DefaultErrorPresenter shows it. A *gqlerror.Error that wraps
//     an error is presented as that error is: its own message is not shown.
//   - Anything else, as veloxgql.Present gives it: a coded error's code
//     and text, UNAUTHENTICATED, FORBIDDEN, NOT_FOUND or BAD_USER_INPUT
//     for velox's scope, policy, edge, validation and constraint errors,
//     and INTERNAL_SERVER_ERROR, "internal error", after log(ctx, err),
//     for the rest. A panic graphql-go recovered is shown so too, but not
//     passed to log: graphql-go has logged it, with its stack.
//
// An error that joins one the client may see with one it may not, as
// errors.Join(coded, driverErr) does, shows the client the first, and is
// logged as well, for the second.
//
// So no entity, constraint, scope or driver text reaches a client through
// velox's errors. An error that is only the cancellation of the request
// (ctx is canceled, and each internal error in err's tree is
// context.Canceled) is not passed to log; anything that failed with it is.
// A nil log records it with slog.DebugContext, as "veloxgql: request
// canceled"; a non-nil log drops it. OnCanceled(f) sends it to f instead.
// graphql-go's default presenter shows every error's text. The error a
// subscription's source function returns (graphql.Subscribe's fn) is
// presented as any other.
func ErrorPresenter(log func(ctx context.Context, err error), opts ...PresenterOption) graphql.ErrorPresenter {
	p := presenterOpts{log: log, canceled: func(context.Context, error) {}}
	if log == nil {
		p.log, p.canceled = slogInternal, slogCanceled
	}
	for _, o := range opts {
		if o.apply == nil {
			panic("graphqlgo.ErrorPresenter: zero PresenterOption")
		}
		o.apply(&p)
	}
	return presenter(p.log, p.canceled)
}

// presenterOpts is what ErrorPresenter's options set.
type presenterOpts struct {
	log, canceled func(ctx context.Context, err error)
}

// PresenterOption configures ErrorPresenter. OnCanceled makes one. The zero
// PresenterOption is not valid: ErrorPresenter panics on it.
type PresenterOption struct{ apply func(*presenterOpts) }

// OnCanceled sets the function an error that is only the cancellation of
// the request goes to, in place of the default: slog at level debug when
// log is nil, and nothing when log is not. A nil f drops such errors. Given
// more than once, the last OnCanceled wins.
func OnCanceled(f func(ctx context.Context, err error)) PresenterOption {
	if f == nil {
		f = func(context.Context, error) {}
	}
	return PresenterOption{func(p *presenterOpts) { p.canceled = f }}
}

// presenter is ErrorPresenter with log for internal errors and canceled for
// the cancellation of the request.
func presenter(log, canceled func(ctx context.Context, err error)) graphql.ErrorPresenter {
	return func(ctx context.Context, err error) *graphql.Error {
		if err == nil {
			return nil
		}
		if _, ok := err.(*graphql.Error); ok { //nolint:errorlint // graphql-go's own, or the application's, not wrapped
			return graphql.DefaultErrorPresenter(ctx, err)
		}
		leaves := gqlcore.InternalLeaves(err, nil, internal)
		logf := log
		if errors.Is(ctx.Err(), context.Canceled) && gqlcore.CanceledOnly(leaves) {
			logf = canceled
		}
		if shown(err) {
			if len(leaves) > 0 {
				logf(ctx, err)
			}
			return graphql.DefaultErrorPresenter(ctx, err)
		}
		code, msg := veloxgql.Present(err)
		if (code == veloxgql.CodeInternal || len(leaves) > 0) && !recoveredPanic(err) {
			logf(ctx, err)
		}
		return &graphql.Error{Message: msg, Extensions: map[string]any{"code": code}, Err: err}
	}
}

// shown reports whether err holds a GraphQL error of the application's or
// graphql-go's that a client is shown as it is: a *graphql.Error or a
// *gqlerror.Error that wraps no error, and err holds no coded error, which
// veloxgql.Present shows first.
func shown(err error) bool {
	if c, _ := gqlcore.Coded(err); c != nil {
		return false
	}
	if g, ok := gqlcore.As[*graphql.Error](err); ok && g.Err == nil {
		return true
	}
	g, ok := gqlcore.As[*gqlerror.Error](err)
	return ok && g.Err == nil
}

// recoveredPanic reports whether err, or an error it wraps, is the error
// graphql-go presents for a panic it recovered, which it has logged with
// the stack. graphql-go does not export its type, so it is known by its
// name; TestPanicErrorTypeName fails when graphql-go renames it. It walks
// the chain as errors.Is does, passing over a nil pointer as gqlcore.Walk
// does.
func recoveredPanic(err error) bool {
	if err == nil || gqlcore.NilPointer(err) {
		return false
	}
	if fmt.Sprintf("%T", err) == "*graphql.panicError" {
		return true
	}
	switch u := err.(type) { //nolint:errorlint // the walk descends through each wrapper itself
	case interface{ Unwrap() error }:
		return recoveredPanic(u.Unwrap())
	case interface{ Unwrap() []error }:
		return slices.ContainsFunc(u.Unwrap(), recoveredPanic)
	}
	return false
}

// slogInternal is ErrorPresenter's log when it is given none.
func slogInternal(ctx context.Context, err error) {
	slog.ErrorContext(ctx, "veloxgql: internal error", logAttrs(ctx, err)...)
}

// logAttrs are the attributes the default log records: the path, the
// operation's name if any, and err.
func logAttrs(ctx context.Context, err error) []any {
	attrs := []any{"path", graphql.PathFrom(ctx).String()}
	if op := graphql.OperationFrom(ctx); op != nil && op.OperationName != "" {
		attrs = append(attrs, "operation", op.OperationName)
	}
	return append(attrs, "err", err)
}

// slogCanceled is what ErrorPresenter records of a canceled request when it
// is given no log.
func slogCanceled(ctx context.Context, err error) {
	slog.DebugContext(ctx, "veloxgql: request canceled", logAttrs(ctx, err)...)
}

// internal reports whether err, presented alone, is an internal error.
func internal(err error) bool {
	if c, _ := gqlcore.Coded(err); c != nil {
		return false
	}
	if gqlErr, ok := gqlcore.As[*gqlerror.Error](err); ok && gqlErr.Err == nil {
		return false
	}
	if g, ok := gqlcore.As[*graphql.Error](err); ok && g.Err == nil {
		return false
	}
	code, _ := veloxgql.Present(err)
	return code == veloxgql.CodeInternal
}
