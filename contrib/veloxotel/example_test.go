package veloxotel_test

import (
	"database/sql"

	"github.com/syssam/velox"
	"github.com/syssam/velox/contrib/veloxotel"
)

// Option returns the velox option that traces a DB and records its metrics,
// through the global providers unless Config names others.
func ExampleOption() {
	var pool *sql.DB // opened by the application
	db := velox.Open(velox.Postgres, pool, veloxotel.Option(veloxotel.Config{
		App:         "shop",
		RecordScope: true,
	}))
	_ = db
}
