package engine

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/syssam/velox/internal/fakeconn"
)

// TestServerFactsKeepTheirCause: a read of the server's version or
// auto-increment step that finds no shard returns ErrNoShard, and a version
// that is not one names the value and keeps the parse error.
func TestServerFactsKeepTheirCause(t *testing.T) {
	ctx := context.Background()
	noShard := OpenShards(MySQL, map[string]Shard{"a": {Primary: DriverConn(0, &fakeconn.Exec{})}},
		[]Option{WithShardFor(func(context.Context) (string, error) { return "", nil })})
	if _, err := autoIncrementStep(ctx, &noShard); !errors.Is(err, ErrNoShard) {
		t.Errorf("autoIncrementStep with no shard = %v, want ErrNoShard", err)
	}
	if _, err := loadVersion(ctx, &noShard); !errors.Is(err, ErrNoShard) {
		t.Errorf("loadVersion with no shard = %v, want ErrNoShard", err)
	}

	bad := newDB(Postgres, &fakeconn.Exec{Cols: []string{"v"}, Rows: [][]any{{"abc"}}}, nil)
	_, err := readVersion(ctx, &bad)
	var ne *strconv.NumError
	if !errors.As(err, &ne) || !strings.Contains(err.Error(), `"abc"`) {
		t.Errorf("readVersion of abc = %v, want the value and a strconv error", err)
	}
	zero := newDB(Postgres, &fakeconn.Exec{Cols: []string{"v"}, Rows: [][]any{{"0"}}}, nil)
	if _, err := readVersion(ctx, &zero); err == nil || !strings.Contains(err.Error(), `"0"`) {
		t.Errorf("readVersion of 0 = %v, want an error naming the value", err)
	}
}
