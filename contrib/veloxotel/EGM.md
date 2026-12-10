# veloxotel

## Overview
Traces and measures velox statements and transactions with OpenTelemetry.
It is a separate Go module (`github.com/syssam/velox/contrib/veloxotel`)
that uses the OpenTelemetry API only. The application chooses the SDK. It
works through velox's `WithAround`, `WithTxAround` and, optionally,
`WithSQLComment` hooks.

## Interface
- [config.go:Option] `Option(cfg Config) velox.Option` returns one
  `velox.Options` of, in order: `velox.WithCallers` (unless `OmitCallers`),
  `velox.WithAround`, `velox.WithTxAround`, and `velox.WithSQLComment` when
  `App` is set. Give it to `velox.Open` after the application's own
  retrying Around hook, for one span per attempt.
- [config.go:Config] `TracerProvider` and `MeterProvider` (nil means the
  global ones), `App` and `CommentTags`, the switches `OmitCallers`,
  `OmitQueryText`, `RecordScope`, `RecordMetricFingerprint` and
  `RecordReturnedRows`, and `Target` or `TargetFor`.
- [config.go:Target] `Namespace`, `Address` and `Port`, which map to
  `db.namespace`, `server.address` and `server.port`.
- Emitted telemetry:
  - [statement.go:adapter.around] A client span per statement execution,
    named `{OP} {table}`. A raw SQL span has no summary and is named by
    [attrs.go:rawName]: `db.namespace`, else `address:port` (the address
    alone without a port), else the db system. Under `TargetFor` it is
    renamed after the statement runs.
  - [tx.go:adapter.txAround] An internal span `velox.tx` per `db.Tx` that
    covers every attempt and the commit, with `retry` events.
  - [metrics.go:adapter.instruments] `db.client.operation.duration` (s),
    `db.client.response.returned_rows` ({row}), `velox.tx.duration` (s) and
    `velox.route.fallbacks` ({fallback}).
- [attrs.go:errorTypeOf] The `error.type` values: `velox.denied`,
  `velox.no_scope`, `velox.unbounded`, `velox.too_many_rows`,
  `velox.timeout`, `constraint.*`, `context.*`, the driver code, or
  `_OTHER`.

## Invariants
- [statement.go:setFailed] No span holds error text. A failure records only
  `error.type` and `exception.type`.
- [statement.go:adapter.queryText] `db.query.text` is never recorded for
  raw SQL without arguments, and argument values are never recorded.
- [attrs.go:operation] [attrs.go:summary] Raw SQL is not parsed and gets no
  operation, collection or summary attributes.
- [metrics.go:adapter.pointAttrs] Metric attributes are bounded. Tags,
  scope, SQL text and call site never go on metrics. The fingerprint does
  only with `RecordMetricFingerprint`, and never on raw SQL's points.
- [statement.go:adapter.attributes] `velox.scope` is recorded only with
  `RecordScope`.
- [statement.go:adapter.around] End attributes are set only on recording
  spans. Metrics are recorded whatever the sampling decision.
- [statement.go:endPanicked] A panic is never recovered. The span ends with
  `_OTHER` and status Error.
- [statement.go:adapter.recordPanicked] A statement whose `next` panics, or
  calls `runtime.Goexit`, still records the duration metric, with
  `error.type` `_OTHER`: a panic value's Go type is not a bounded set.
- [statement.go:adapter.around] Statement duration excludes the `Iter`
  loop body. A failover is counted once per run.
- [errwalk.go:walkErr] Error classification skips typed-nil pointers.
- [shape.go:maxShapes] [shape.go:maxTagKeys] Caches hold at most 2048
  shapes and 256 tag keys.
- [attrs.go:schemaURL] Attribute names follow semconv v1.43.0, and no
  semconv package is imported.

## Side Effects
- [config.go:newAdapter] Reads `otel.GetTracerProvider()` and
  `otel.GetMeterProvider()` when none are given.
- [statement.go:adapter.around] [tx.go:adapter.txAround] Start and end
  spans. [metrics.go:adapter.record] [tx.go:txRecord] Record metrics.
- [metrics.go:handle] Instrument errors go to `otel.Handle`.
- [config.go:Option] With `App` set, velox appends an SQL comment to every
  statement. With callers on, the comment carries the call site, so pgx
  prepares one statement per call site per connection.
- [shape.go:cache.put] Updates in-process caches.
  [version.go:version] Reads the build info once.

## Verification
- Run: `cd contrib/veloxotel && go test ./...`
