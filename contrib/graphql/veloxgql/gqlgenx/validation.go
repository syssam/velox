package gqlgenx

import (
	"maps"
	"slices"
	"sync"

	"github.com/vektah/gqlparser/v2/validator/core"
	"github.com/vektah/gqlparser/v2/validator/rules"

	"github.com/syssam/velox"
	"github.com/syssam/velox/contrib/graphql/veloxgql"
)

// QuietValidation returns the rules function for gqlgen's
// SetValidationRulesFn that validates as gqlgen does, with no "Did you
// mean" suggestions and at most the MaxErrors of db's limits
// (veloxgql.LimitsOf; veloxgql.DefaultLimits() for a nil db). It is opt-in,
// for a server open to clients, with SetDisableSuggestion:
//
//	srv.SetDisableSuggestion(true)
//	srv.SetValidationRulesFn(gqlgenx.QuietValidation(db))
//
// gqlgen's SetDisableSuggestion alone quiets one rule, an unknown field's.
// QuietValidation also quiets those of an unknown argument, type, enum or
// input value, and a scalar's subfield: each suggestion names the schema's
// fields and takes about 25 KB. An error over MaxErrors is left out, with
// one error that says so.
//
// The rules other than the field rule run as one, so a request gqlgen has
// not cached makes about 70 allocations fewer than under gqlgen's 28
// rules. The field rule has the name gqlgen gives it under
// SetDisableSuggestion, which keeps it. Without SetDisableSuggestion
// gqlgen swaps it for its own, which suggests and is not held to
// MaxErrors; every other rule still runs quiet.
func QuietValidation(db *velox.DB) func() *rules.Rules {
	most := veloxgql.LimitsOf(db).MaxErrors
	return func() *rules.Rules { return quietValidation(most) }
}

// quietRuleName names the rule that runs quietRules. gqlgen removes and
// adds rules by gqlparser's names only, so it keeps this one.
const quietRuleName = "VeloxQuietRules"

var (
	quietOnce sync.Once
	quiet     []core.RuleFunc
)

// quietRules are gqlparser's default rules with no suggestions, less the
// field rule, in the order of their names.
func quietRules() []core.RuleFunc {
	quietOnce.Do(func() {
		d := rules.NewDefaultRules()
		d.RemoveRule("FieldsOnCorrectType")
		for _, r := range []struct {
			name string
			rule core.Rule
		}{
			{"KnownArgumentNames", rules.KnownArgumentNamesRuleWithoutSuggestions},
			{"KnownTypeNames", rules.KnownTypeNamesRuleWithoutSuggestions},
			{"ScalarLeafs", rules.ScalarLeafsRuleWithoutSuggestions},
			{"ValuesOfCorrectType", rules.ValuesOfCorrectTypeRuleWithoutSuggestions},
		} {
			d.RemoveRule(r.name)
			d.AddRule(r.rule.Name, r.rule.RuleFunc)
		}
		inner := d.GetInner()
		for _, name := range slices.Sorted(maps.Keys(inner)) {
			quiet = append(quiet, inner[name])
		}
	})
	return quiet
}

// quietValidation is the quiet field rule and quietRules, held together to
// at most most errors, for one validation. The field rule and an empty
// rule have the names of the rules gqlgen adds when they are absent under
// SetDisableSuggestion (one at v0.17.86, two at v0.17.98), so that it adds
// none. quietRules run under a name gqlgen never removes.
func quietValidation(most int) *rules.Rules {
	n := 0
	limit := func(addError core.AddErrFunc) core.AddErrFunc {
		return func(opts ...core.ErrorOption) {
			switch n++; {
			case n <= most:
				addError(opts...)
			case n == most+1:
				addError(core.Message("over %d validation errors: the rest are left out", most))
			}
		}
	}
	field := rules.FieldsOnCorrectTypeRuleWithoutSuggestions
	return rules.NewRules(core.Rule{
		Name:     rules.ScalarLeafsRuleWithoutSuggestions.Name,
		RuleFunc: func(*core.Events, core.AddErrFunc) {},
	}, core.Rule{
		Name: field.Name,
		RuleFunc: func(obs *core.Events, addError core.AddErrFunc) {
			field.RuleFunc(obs, limit(addError))
		},
	}, core.Rule{
		Name: quietRuleName,
		RuleFunc: func(obs *core.Events, addError core.AddErrFunc) {
			limited := limit(addError)
			for _, rule := range quietRules() {
				rule(obs, limited)
			}
		},
	})
}
