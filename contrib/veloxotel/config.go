package veloxotel

import (
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/syssam/velox"
)

// Config configures the adapter. The zero Config traces into the global
// TracerProvider and measures into the global MeterProvider, with call sites
// recorded and no SQL comment.
type Config struct {
	// Providers.
	TracerProvider trace.TracerProvider // nil: otel.GetTracerProvider()
	MeterProvider  metric.MeterProvider // nil: otel.GetMeterProvider()

	// SQL comment.

	// App names the application in the SQL comment; empty: no comment. With
	// call sites recorded (the default), the comment carries the call site, so
	// pgx prepares a statement per call site per connection: see the package
	// doc on sizing its cache.
	App string
	// CommentTags are the velox.WithTags keys the SQL comment carries, in
	// this order. List only tags whose values are stable per code path (a
	// route template, never an ID): see velox.WithSQLComment.
	CommentTags []string

	// What a span or metric carries. The defaults are the safe ones.

	OmitCallers bool // leave call sites out: no code.* attributes, one SQL comment per shape
	// OmitQueryText leaves db.query.text off spans. A builder statement's
	// text holds no value, and raw SQL's is recorded only when it has
	// arguments; set it when raw SQL with arguments may also write a literal,
	// such as an email, into its text.
	OmitQueryText bool
	RecordScope   bool // add velox.scope, the scope values of the context, to spans

	// RecordMetricFingerprint adds velox.fingerprint to the statement
	// metrics. A fingerprint is one per SQL text, so the attribute has more
	// values than the code has queries: each LIMIT value is a text of its
	// own, as LIMIT is a literal in every dialect, and so is each padded
	// length of an In list on MySQL and SQLite (1, 2, 4, … 1024, then steps
	// of 1024). Raw SQL's points never carry it, as raw text may hold
	// literals.
	RecordMetricFingerprint bool

	RecordReturnedRows bool // add db.response.returned_rows to spans

	// Which server ran it.

	// Target names the server every statement and transaction runs on, for
	// its span and its duration point. The adapter sees no connection
	// string: give it in the database system's form.
	Target Target
	// TargetFor names the server per route, for a DB with shards or
	// replicas; when set, it is used instead of Target. It is called once
	// per statement, after it ran, with its final route: a read that fell
	// over from a failed replica names the primary. Its attributes are
	// therefore not a statement's start attributes. A transaction's route
	// is known when it starts: TargetFor is called with it then, once, for
	// its span and its duration point. The package doc has an example. It
	// must be safe for concurrent use.
	TargetFor func(r velox.Route) Target
}

// Target names the database server a statement ran on. A zero field
// leaves its attribute off.
type Target struct {
	Namespace string // db.namespace: PostgreSQL "{database}|{schema}", MySQL the database
	Address   string // server.address: the host name, IP address or socket
	Port      int    // server.port, set only with Address
}

// Option returns the velox option that traces and measures every statement
// and transaction. It is velox.Options of velox.WithCallers unless
// OmitCallers is set, velox.WithAround, velox.WithTxAround, and
// velox.WithSQLComment when App is set. Place it after an Around hook of your
// own that retries, to get one span per attempt.
func Option(cfg Config) velox.Option {
	a := newAdapter(cfg)
	opts := make([]velox.Option, 0, 4)
	if !cfg.OmitCallers {
		opts = append(opts, velox.WithCallers())
	}
	opts = append(opts, velox.WithAround(a.around), velox.WithTxAround(a.txAround))
	if cfg.App != "" {
		opts = append(opts, velox.WithSQLComment(cfg.App, cfg.CommentTags...))
	}
	return velox.Options(opts...)
}

// adapter turns velox's statements and transactions into spans and metric
// points, for one Config.
type adapter struct {
	cfg     Config
	tracer  trace.Tracer
	target  []attribute.KeyValue // Config.Target's, built once; nil with TargetFor
	shapes  cache[*shape]        // per fingerprint: see shapeOf
	tagKeys cache[attribute.Key] // per tag key: see tagKey
	// The span kinds' options, built once: each call of WithSpanKind
	// allocates one.
	clientKind, internalKind trace.SpanStartOption

	duration   metric.Float64Histogram // db.client.operation.duration, s
	returned   metric.Int64Histogram   // db.client.response.returned_rows, {row}
	txDuration metric.Float64Histogram // velox.tx.duration, s
	fallbacks  metric.Int64Counter     // velox.route.fallbacks, {fallback}
}

func newAdapter(cfg Config) *adapter {
	tp := cfg.TracerProvider
	if tp == nil {
		tp = otel.GetTracerProvider()
	}
	mp := cfg.MeterProvider
	if mp == nil {
		mp = otel.GetMeterProvider()
	}
	if cfg.TargetFor != nil {
		cfg.Target = Target{} // TargetFor is used instead, everywhere
	}
	a := &adapter{cfg: cfg, target: cfg.Target.appendTo(nil), tracer: tp.Tracer(modulePath,
		trace.WithInstrumentationVersion(version()), trace.WithSchemaURL(schemaURL)),
		clientKind: trace.WithSpanKind(trace.SpanKindClient), internalKind: trace.WithSpanKind(trace.SpanKindInternal)}
	a.shapes.max, a.tagKeys.max = maxShapes, maxTagKeys
	a.instruments(mp.Meter(modulePath,
		metric.WithInstrumentationVersion(version()), metric.WithSchemaURL(schemaURL)))
	return a
}
