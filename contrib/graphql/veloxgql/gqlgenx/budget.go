package gqlgenx

import (
	"context"
	"encoding"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sync/atomic"
	"time"

	"github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/syssam/velox"
	"github.com/syssam/velox/contrib/graphql/veloxgql"
	"github.com/syssam/velox/contrib/graphql/veloxgql/internal/gqlcore"
)

// ResponseLimit returns the gqlgen handler extension that holds a response to
// the limits of db (veloxgql.LimitsOf; veloxgql.DefaultLimits() for a nil
// db) that a request's cost cannot see: MaxResponseBytes, MaxErrors and
// Timeout. It is opt-in, for a server open to clients:
//
//	srv.Use(gqlgenx.ResponseLimit(db))
//
// It holds a response's strings, bytes and JSON to MaxResponseBytes and its
// errors to MaxErrors, and a query or a mutation to Timeout, and stops the
// request there: what is not yet resolved does not run, and a statement
// running is cancelled. The response is replaced with data null and one
// error for what stopped it: veloxgql.ErrResponseTooLarge or
// veloxgql.ErrTooManyErrors, of the code veloxgql.CodeTooCostly, or
// veloxgql.ErrTimeout, of veloxgql.CodeTimeout. A mutation under
// Transactioner rolls back, whichever extension the server uses first.
//
// A subscription has no Timeout, and each of its events has its own counts.
// Values of a string, bytes or JSON kind are counted, with a pointer to one
// and a list, map or struct of them, such as the []*string of a [String]
// field or a Map scalar's map[string]any at any depth; a list's elements
// are a byte each more, so a list of numbers counts too. A custom scalar of
// a struct type counts what its MarshalGQL, MarshalJSON or MarshalText
// writes, but for a time. A lone number or bool is not counted. A deadline
// of the application's, the
// request's or a transaction's, is not the Timeout, and its errors are the
// fields' own. ErrorPresenter drops the errors past MaxErrors as they are
// made; under another presenter they are made and dropped at the end.
func ResponseLimit(db *velox.DB) graphql.HandlerExtension {
	return &responseLimit{limits: veloxgql.LimitsOf(db)}
}

// responseLimit is ResponseLimit's extension.
type responseLimit struct{ limits veloxgql.Limits }

var (
	_ graphql.OperationInterceptor = (*responseLimit)(nil)
	_ graphql.ResponseInterceptor  = (*responseLimit)(nil)
)

// ExtensionName implements graphql.HandlerExtension.
func (*responseLimit) ExtensionName() string { return "VeloxResponseLimit" }

// Validate implements graphql.HandlerExtension.
func (*responseLimit) Validate(graphql.ExecutableSchema) error { return nil }

// InterceptOperation implements graphql.OperationInterceptor: a query's or
// a mutation's responses share one count and one Timeout, and each field of
// the operation is counted (countFields).
func (*responseLimit) InterceptOperation(ctx context.Context, next graphql.OperationHandler) graphql.ResponseHandler {
	oc := graphql.GetOperationContext(ctx)
	if op := oc.Operation; op == nil || op.Operation != ast.Subscription {
		ctx = context.WithValue(ctx, operationKey{}, new(operation))
	}
	oc.ResolverMiddleware = countFields(oc.ResolverMiddleware)
	return next(ctx)
}

// InterceptResponse implements graphql.ResponseInterceptor: a query's or a
// mutation's first response starts its Timeout, and every response holds to
// MaxResponseBytes and MaxErrors: one over them is replaced, with one error
// for what stopped it and data null. An error response gqlgen makes without
// running the operation passes through.
func (l *responseLimit) InterceptResponse(ctx context.Context, next graphql.ResponseHandler) *graphql.Response {
	given := ctx
	ctx, r, done := l.operationResponse(ctx)
	resp := next(ctx)
	r.expired()
	done(resp)
	return l.finish(given, r, resp)
}

// countFields wraps an operation's field middleware, next: it counts what a
// field gives its response, and a field of a response that has stopped does
// nothing. It is the operation's middleware, not a graphql.FieldInterceptor,
// whose chain makes a closure for each field it resolves.
func countFields(next graphql.FieldMiddleware) graphql.FieldMiddleware {
	return func(ctx context.Context, resolve graphql.Resolver) (any, error) {
		r, _ := ctx.Value(responseKey{}).(*response)
		if r == nil {
			return next(ctx, resolve)
		}
		if r.why.Load() != 0 {
			return nil, nil
		}
		v, err := next(ctx, resolve)
		if err != nil {
			r.failed(ctx)
			return v, err
		}
		if !object(ctx) {
			r.count(v)
		}
		return v, nil
	}
}

// object reports whether the field ctx resolves has a selection set: its
// value is a row, or rows, whose fields count when they resolve.
func object(ctx context.Context) bool {
	fc := graphql.GetFieldContext(ctx)
	return fc != nil && len(fc.Field.Selections) > 0
}

// What stopped a response: a limit, in the order they are looked for.
const (
	stopBytes int32 = iota + 1
	stopErrors
	stopTimeout
)

// responseKey is the context key of a response's *response.
type responseKey struct{}

// operationKey is the context key of a query's or a mutation's *operation.
type operationKey struct{}

// operation is what a query or a mutation holds across its responses: @defer's are
// resolved on the first one's context, under its limits. end lets go of that context's
// Timeout, once the last response is out.
type operation struct {
	first *response
	end   func()
}

// response is what the limits keep of one response, which the fields' goroutines share:
// a subscription's event is one, and a query's or a mutation's responses share theirs.
type response struct {
	limits veloxgql.Limits
	// bytes, fieldErrs and presented count its values and its errors. fieldErrs holds
	// under any presenter, and presented under ErrorPresenter sees the errors no resolver
	// returned, and keeps those past the limit from being made.
	bytes, fieldErrs, presented atomic.Int64
	// why is what stopped it, or 0.
	why atomic.Int32
	// cancel ends what its fields run, timeout is the context Timeout is on, and
	// parent the one it was added to; nil for a subscription's event.
	cancel          context.CancelFunc
	timeout, parent context.Context
}

// expired stops the response and reports true if its Timeout ran out. A deadline of
// the application's, the request's or a transaction's (velox.TxTimeout), is the
// application's: a field's context can end by one of those first.
func (r *response) expired() bool {
	if r.timeout != nil && r.parent.Err() == nil && errors.Is(r.timeout.Err(), context.DeadlineExceeded) {
		r.stop(stopTimeout)
		return true
	}
	return false
}

// failed counts err, a field's error; ctx is the field's context. A field that failed
// as the Timeout ended its context is the Timeout's, not an error of its own: at the
// deadline they all fail, before the Timeout's own callback runs. One that failed as
// the request went away counts for nothing, as no one reads its response.
func (r *response) failed(ctx context.Context) {
	switch {
	case ctx.Err() == nil:
	case r.expired():
		return
	case r.parent != nil && r.parent.Err() != nil:
		return
	}
	r.fieldError()
}

// stop stops the response, for the first reason given.
func (r *response) stop(why int32) {
	if r.why.CompareAndSwap(0, why) && r.cancel != nil {
		r.cancel()
	}
}

// fieldError counts an error a resolver returned.
func (r *response) fieldError() {
	if r.fieldErrs.Add(1) > int64(r.limits.MaxErrors) {
		r.stop(stopErrors)
	}
}

// admit reports whether a response keeps one more error.
func (r *response) admit() bool {
	if why := r.why.Load(); why != 0 && why != stopErrors {
		return false // replaced whole, and what its stop cancelled is no internal error
	}
	if r.presented.Add(1) > int64(r.limits.MaxErrors) {
		r.stop(stopErrors)
		return false
	}
	return true
}

// count counts v, a field's value.
func (r *response) count(v any) {
	if n := valueBytes(v); n > 0 && r.bytes.Add(n) > int64(r.limits.MaxResponseBytes) {
		r.stop(stopBytes)
	}
}

// valueBytes is what v, a scalar field's value, writes in a response, if
// it can hold more than a fixed few bytes: a string as it is escaped,
// []byte as base64, and JSON and json.RawMessage as they are. A pointer,
// list, map or struct counts the strings and bytes it holds, a map's keys
// and a struct's exported fields, as a Map scalar's map[string]any does,
// and a list a byte for each element. A custom scalar of a struct type
// counts its own encoding (marshaledBytes). A lone number is 0: it costs
// one type switch. It reads a string once more, which gqlgen does in
// writing it.
func valueBytes(v any) int64 {
	switch x := v.(type) {
	case string:
		return quotedLen(x)
	case *string:
		if x != nil {
			return quotedLen(*x)
		}
	case veloxgql.Bytes:
		return int64(base64.StdEncoding.EncodedLen(len(x)))
	case *veloxgql.Bytes:
		if x != nil {
			return int64(base64.StdEncoding.EncodedLen(len(*x)))
		}
	case veloxgql.JSON:
		return int64(len(x))
	case json.RawMessage:
		return int64(len(x))
	case []byte:
		return int64(base64.StdEncoding.EncodedLen(len(x)))
	case []string:
		n := int64(len(x))
		for _, s := range x {
			n += quotedLen(s)
		}
		return n
	case nil, bool, int, int32, int64, float64:
		return 0
	}
	if n, ok := marshaledBytes(v); ok {
		return n
	}
	// A type of the application's whose kind is one of those, a pointer to
	// one, or a list, map or struct holding them, such as the []*string of
	// a [String] field. A list of numbers or bools is a byte an element.
	if !sized(reflect.TypeOf(v), 0) {
		return listLen(reflect.ValueOf(v))
	}
	return reflectBytes(reflect.ValueOf(v), 0)
}

// listLen is the length of v, a list or a pointer to one; 0 for another
// value.
func listLen(v reflect.Value) int64 {
	for i := 0; v.Kind() == reflect.Pointer && !v.IsNil() && i < maxUnwrap; i++ {
		v = v.Elem()
	}
	if v.Kind() == reflect.Slice || v.Kind() == reflect.Array {
		return int64(v.Len())
	}
	return 0
}

// marshaledBytes is what v, a custom scalar of a struct type, writes, by its
// MarshalGQL, MarshalGQLContext, MarshalJSON or MarshalText: its fields may
// be unexported, so its own encoding is what it costs. A time, of a fixed
// few bytes and in many responses, is not marshalled; nor is a value of
// another kind, which reflectBytes reads. ok is false when v is not such a
// scalar.
func marshaledBytes(v any) (int64, bool) {
	t := reflect.TypeOf(v)
	for i := 0; t.Kind() == reflect.Pointer; i++ {
		if i >= maxUnwrap { // type P *P
			return 0, false
		}
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct || t == reflect.TypeFor[time.Time]() {
		return 0, false
	}
	var w countWriter
	switch m := v.(type) {
	case graphql.ContextMarshaler:
		if err := m.MarshalGQLContext(context.Background(), &w); err != nil {
			return 0, true
		}
	case graphql.Marshaler:
		m.MarshalGQL(&w)
	case json.Marshaler:
		b, err := m.MarshalJSON()
		if err != nil {
			return 0, true
		}
		return int64(len(b)), true
	case encoding.TextMarshaler:
		b, err := m.MarshalText()
		if err != nil {
			return 0, true
		}
		return int64(len(b)), true
	default:
		return 0, false
	}
	return w.n, true
}

// countWriter counts the bytes written to it.
type countWriter struct{ n int64 }

func (w *countWriter) Write(p []byte) (int, error) {
	w.n += int64(len(p))
	return len(p), nil
}

// maxSizedDepth bounds the lists, maps and structs sized and reflectBytes
// look through, and the pointers sized does. A GraphQL list nests one level
// per [ ], so no schema comes near it, and a type that holds itself, such
// as type L []L, ends at it instead of overflowing the stack. A value
// deeper, such as a Map scalar's, is counted as encoding/json writes it.
const maxSizedDepth = 16

// maxUnwrap bounds the pointers and interfaces reflectBytes unwraps between
// two levels, which do not count as levels: a value that holds itself
// through them alone, as var p any; p = &p does, ends there.
const maxUnwrap = 64

// sized reports whether a value of type t can hold more than a fixed few
// bytes: t is a string, a []byte, a JSON, an interface, or a pointer to,
// list, map or struct of one, under maxSizedDepth levels; depth is the
// levels above t. A list of numbers is not, so it costs no walk.
func sized(t reflect.Type, depth int) bool {
	for ; t.Kind() == reflect.Pointer; depth++ {
		if depth >= maxSizedDepth {
			return false
		}
		t = t.Elem()
	}
	if depth >= maxSizedDepth {
		return false
	}
	switch t.Kind() {
	case reflect.String, reflect.Interface:
		return true
	case reflect.Slice:
		return t.Elem().Kind() == reflect.Uint8 || sized(t.Elem(), depth+1)
	case reflect.Array:
		return sized(t.Elem(), depth+1)
	case reflect.Map:
		return sized(t.Key(), depth+1) || sized(t.Elem(), depth+1)
	case reflect.Struct:
		for f := range t.Fields() {
			if f.IsExported() && sized(f.Type, depth+1) {
				return true
			}
		}
	}
	return false
}

// reflectBytes is valueBytes of v, depth levels down. At maxSizedDepth it
// counts v as encoding/json writes it, which ends on a value that holds
// itself, and so does not recurse without end. Each element of a list is a
// byte more, its separator, whatever it holds.
func reflectBytes(v reflect.Value, depth int) int64 {
	for i := 0; v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface; i++ {
		if v.IsNil() || i >= maxUnwrap {
			return 0
		}
		v = v.Elem()
	}
	if depth >= maxSizedDepth {
		return jsonBytes(v)
	}
	var n int64
	switch v.Kind() {
	case reflect.String:
		return quotedLen(v.String())
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			if t := v.Type(); t == reflect.TypeFor[veloxgql.JSON]() || t == reflect.TypeFor[json.RawMessage]() {
				return int64(v.Len()) // as it is, not as base64
			}
			return int64(base64.StdEncoding.EncodedLen(v.Len()))
		}
		n = int64(v.Len())
		for i := range v.Len() {
			n += reflectBytes(v.Index(i), depth+1)
		}
	case reflect.Array:
		n = int64(v.Len())
		for i := range v.Len() {
			n += reflectBytes(v.Index(i), depth+1)
		}
	case reflect.Map:
		for it := v.MapRange(); it.Next(); {
			n += reflectBytes(it.Key(), depth+1) + reflectBytes(it.Value(), depth+1)
		}
	case reflect.Struct:
		t := v.Type()
		for i := range v.NumField() {
			if t.Field(i).IsExported() {
				n += reflectBytes(v.Field(i), depth+1)
			}
		}
	}
	return n
}

// jsonBytes is the length of v as encoding/json writes it, or 0 when it
// cannot: v holds a cycle, a channel or a function, or is unexported.
func jsonBytes(v reflect.Value) int64 {
	if !v.CanInterface() {
		return 0
	}
	b, err := json.Marshal(v.Interface())
	if err != nil {
		return 0
	}
	return int64(len(b))
}

// quotedLen is the bytes of s as gqlgen quotes it, past the quotes.
func quotedLen(s string) int64 {
	n := int64(len(s))
	for i := range len(s) {
		switch c := s[i]; {
		case c == '"' || c == '\\' || c == '\t' || c == '\n' || c == '\r':
			n++
		case c < 0x20:
			n += 5 // \u00XX
		}
	}
	return n
}

// operationResponse is the response ctx, a response's context, belongs to, and the context
// its fields run in. The first of a query or a mutation starts its Timeout. done, given
// the response made, ends what the first response started when it is the last one out:
// @defer's fragments run on the first one's context until then, and each of their
// responses is one more.
func (l *responseLimit) operationResponse(ctx context.Context) (context.Context, *response, func(*graphql.Response)) {
	op, _ := ctx.Value(operationKey{}).(*operation)
	if op == nil {
		// A subscription's event, each under the limits anew.
		r := &response{limits: l.limits}
		return context.WithValue(ctx, responseKey{}, r), r, func(*graphql.Response) {}
	}
	done := func(resp *graphql.Response) {
		if resp == nil || resp.HasNext == nil || !*resp.HasNext {
			op.end()
		}
	}
	if op.first != nil {
		return context.WithValue(ctx, responseKey{}, op.first), op.first, done
	}
	r := &response{limits: l.limits, parent: ctx}
	op.first = r
	ctx, cancel := context.WithTimeout(ctx, l.limits.Timeout)
	r.cancel, r.timeout = cancel, ctx
	stop := context.AfterFunc(ctx, func() { r.expired() })
	op.end = func() {
		stop()
		cancel()
	}
	return context.WithValue(ctx, responseKey{}, r), r, done
}

// finish is resp, the response r made, or what replaces it when r stopped. ctx is the
// response's context as gqlgen gave it, which presents an error.
// No response is the end of a stream, and stays so: gqlgen's streaming transports ask
// until they get none, and an error made for it would be sent without end.
func (*responseLimit) finish(ctx context.Context, r *response, resp *graphql.Response) *graphql.Response {
	why := r.why.Load()
	if why == 0 || resp == nil {
		return resp
	}
	out := new(graphql.Response)
	*out = *resp
	out.Data, out.Errors = nil, nil
	if why == stopErrors {
		out.Errors = resp.Errors[:min(len(resp.Errors), r.limits.MaxErrors)]
	}
	var err *gqlcore.Error
	switch why {
	case stopBytes:
		err = &gqlcore.Error{Code: veloxgql.CodeTooCostly, Err: veloxgql.ErrResponseTooLarge,
			Msg: fmt.Sprintf("%v: its values are over %d bytes", veloxgql.ErrResponseTooLarge, r.limits.MaxResponseBytes)}
	case stopErrors:
		err = &gqlcore.Error{Code: veloxgql.CodeTooCostly, Err: veloxgql.ErrTooManyErrors,
			Msg: fmt.Sprintf("%v: over %d: the rest are left out, and it stopped", veloxgql.ErrTooManyErrors, r.limits.MaxErrors)}
	default:
		err = &gqlcore.Error{Code: veloxgql.CodeTimeout, Err: veloxgql.ErrTimeout,
			Msg: fmt.Sprintf("%v: it ran over %v", veloxgql.ErrTimeout, r.limits.Timeout)}
	}
	rctx := graphql.WithFreshResponseContext(ctx)
	graphql.AddError(rctx, &gqlerror.Error{Err: err, Message: err.Error(), Extensions: err.Extensions()})
	out.Errors = append(gqlerror.List(nil), out.Errors...)
	out.Errors = append(out.Errors, graphql.GetErrors(rctx)...)
	return out
}
