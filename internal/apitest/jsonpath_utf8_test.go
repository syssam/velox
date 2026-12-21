package apitest

import (
	"strings"
	"testing"

	"github.com/syssam/velox"
	"github.com/syssam/velox/internal/apitest/fixture"
	"github.com/syssam/velox/internal/fakeconn"
)

// TestJSONPathKeyNotUTF8: a JSON path key that is not valid UTF-8 fails
// the statement on every dialect and in every form, before anything is
// sent. Only PostgreSQL's containment checked it; elsewhere the bytes were
// written into the path as they were.
func TestJSONPathKeyNotUTF8(t *testing.T) {
	J := fixture.JDocs
	const bad = "a\xffb"
	for _, d := range []velox.Dialect{velox.Postgres, velox.MySQL, velox.SQLite} {
		for name, p := range map[string]velox.Pred[fixture.JDoc]{
			"Text":        J.Attrs.Text(bad).EQ("x"),
			"Number":      J.Attrs.Number(bad).GT(1),
			"HasKey":      J.Attrs.HasKey(bad),
			"Array":       J.Attrs.Array(bad).Has(1),
			"HasFieldKey": J.Tags.Array().HasFieldKey(bad),
		} {
			e := &fakeconn.Exec{}
			db := openFake(d, e)
			_, err := db.Query[fixture.JDoc]().Where(p).Limit(1).All(ctx)
			if err == nil || !strings.Contains(err.Error(), "UTF-8") || e.Calls != 0 {
				t.Errorf("%v %s: %v, calls %d; want a UTF-8 error and nothing sent", d, name, err, e.Calls)
			}
		}
	}
}
