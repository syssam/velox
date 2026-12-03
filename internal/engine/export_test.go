package engine

import (
	"database/sql"
	"strings"
)

// A JSON column's destination must stay unwrapped: conn wraps no sql.Scanner.
var _ sql.Scanner = (*codecScanner)(nil)

// What follows lets the package's external tests (package engine_test) reach
// what the engine keeps private; nothing outside the tests needs it.

// Entries is a copy of the shapes c holds, by entity and key, taken under
// c's lock.
func (c *RenderCache) Entries() map[*EntityInfo]map[string]cached {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make(map[*EntityInfo]map[string]cached, len(c.byEntity))
	for in, shapes := range c.byEntity {
		m := make(map[string]cached, len(shapes))
		for key, e := range shapes {
			m[key] = e.cached
		}
		out[in] = m
	}
	return out
}

// HeldBytes is the key, text and fingerprint bytes c holds.
func (c *RenderCache) HeldBytes() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.bytes
}

// QuoteIdent writes the identifier s to b, quoted for d.
func QuoteIdent(d Dialect, b *strings.Builder, s string) { quote(d, b, s) }

// EdgeThroughOf is the join entity of e; nil when e has none.
func EdgeThroughOf(e EdgeDescriptor) *Through { return e.through }

// InfoHooks is in's hooks, outermost first.
func InfoHooks(in *EntityInfo) []HookFn { return in.hooks }

// InfoFilters is in's interceptors' Filters, in order.
func InfoFilters(in *EntityInfo) []FilterFn { return in.filters }

// SetInfoFilters sets in's interceptors' Filters.
func SetInfoFilters(in *EntityInfo, fs []FilterFn) { in.filters = fs }

// SetInfoPolicy sets in's policy.
func SetInfoPolicy(in *EntityInfo, p *EntityPolicy) { in.policy = p }

// InfoRels is in's relations, in the order of the generated shape.
func InfoRels(in *EntityInfo) []*relation { return in.rels }

// SetStmtUpsertPolicy sets st's record that the scope added the policy's
// conditions to its upsert.
func SetStmtUpsertPolicy(st *Statement, on bool) { st.upsertPolicy = on }
