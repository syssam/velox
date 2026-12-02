package integration

import (
	"fmt"
	"slices"
	"testing"

	"github.com/syssam/velox"
	"github.com/syssam/velox/internal/testmodel"
	"github.com/syssam/velox/untyped"
)

// TestOrderValuesDistance: rows ordered by their great-circle distance
// from a point, a float computed with trigonometric functions, page through
// OrderValues and AfterValues with no row repeated or skipped, in the order
// the database gives the whole list, ascending and descending, at each page
// size, on every dialect. The expression's value is read back as a float
// and bound again, so the pages stay exact where a float round trip could
// move a row across a boundary.
func TestOrderValuesDistance(t *testing.T) {
	each(t, func(t *testing.T, tg target) {
		// A row's latitude is its Total, its longitude its ID.
		lats := []float64{48.85, 51.5, 40.71, -33.86, 35.68, 55.75, 19.43, -22.9, 1.35, 64.14, 37.77, 52.52, 41.9}
		rows := make([]testmodel.Invoice, len(lats))
		for i := range rows {
			rows[i] = newInvoice(8, fmt.Sprintf("D%02d", i))
			rows[i].ID, rows[i].Total = int64(700+i*13), lats[i]
		}
		if err := tg.db.InsertAll(rows).Exec(ctx); err != nil {
			t.Fatal(err)
		}
		const refLat, refLng = 25.03, 121.56
		km := velox.Calc[testmodel.Invoice](`2 * 6371 * ASIN(SQRT(
			SIN(RADIANS(? - ?) / 2) * SIN(RADIANS(? - ?) / 2) +
			COS(RADIANS(?)) * COS(RADIANS(?)) *
			SIN(RADIANS(? - ?) / 2) * SIN(RADIANS(? - ?) / 2)))`,
			I.Total, refLat, I.Total, refLat, refLat, I.Total, I.ID, refLng, I.ID, refLng)
		for _, desc := range []bool{false, true} {
			by := km.Asc()
			if desc {
				by = km.Desc()
			}
			q := untyped.FromQuery(tg.db.Query[testmodel.Invoice]().Where(I.ID.GTE(700), I.OrgID.EQ(8)).OrderBy(by, I.ID.Asc())).OrderValues()
			all, err := q.AllowUnbounded().All(ctx)
			if err != nil {
				t.Fatalf("desc %v: %v", desc, err)
			}
			want := ids(untyped.RowsOf[testmodel.Invoice](all))
			if len(want) != len(rows) {
				t.Fatalf("desc %v: %d rows, want %d", desc, len(want), len(rows))
			}
			if byID := ids(rows); !desc && slices.Equal(want, byID) {
				t.Fatalf("the distance order is the key order %v: the test proves nothing", byID)
			}
			for n := 1; n <= 5; n++ {
				var got []int64
				page, err := q.Limit(n).All(ctx)
				for err == nil && page.Len() > 0 && len(got) <= len(rows) {
					got = append(got, ids(untyped.RowsOf[testmodel.Invoice](page))...)
					last := page.Len() - 1
					page, err = q.AfterValues(page.At(last), page.OrderValues(last)).Limit(n).All(ctx)
				}
				if err != nil {
					t.Fatalf("desc %v, %d a page: %v", desc, n, err)
				}
				if !slices.Equal(got, want) {
					t.Errorf("desc %v, %d a page:\n got %v\nwant %v", desc, n, got, want)
				}
			}
		}
	})
}
