// Package h holds the edge setters and handle writes the handles analyzer
// reports, and those it leaves, on velox's test model and on hgen.
package h

import (
	"github.com/syssam/velox"
	"github.com/syssam/velox/veloxvet/testdata/hgen"

	tm "github.com/syssam/velox/internal/testmodel"
)

// Via edges are read-only: every setter fails.
func via(ids []int64) []velox.Setter[tm.Environment] {
	return []velox.Setter[tm.Environment]{
		tm.Environments.Descendants.Add(1),                                                   // want `Add fails at run time: velox: testmodel.Environment: edge descendants: it is a Via edge, derived from declared edges and read-only; write the edges it is derived from`
		tm.Environments.Ancestors.Remove(1),                                                  // want `Remove fails at run time: .* edge ancestors: it is a Via edge`
		tm.Environments.Siblings.Clear(),                                                     // want `Clear fails at run time: .* edge siblings: it is a Via edge`
		tm.Environments.LiveDescendants.Add(ids...),                                          // want `Add fails at run time`
		tm.Environments.Descendants.Where(tm.Environments.Live.EQ(true)).LimitEach(2).Add(1), // want `Add fails at run time: .* edge descendants`
		(tm.Environments.Descendants).Clear(),                                                // want `Clear fails at run time`
	}
}

// viaSet is Set of a Via.
func viaSet() velox.Setter[tm.Deployment] {
	return tm.Deployments.LiveEnvironment.Set(3) // want `Set fails at run time: velox: testmodel.Deployment: edge live_environment: it is a Via edge`
}

// Keys on the owner's row are set by Set; keys on the target's by Add.
func keyed() []velox.Setter[tm.Environment] {
	return []velox.Setter[tm.Environment]{
		tm.Environments.Project.Add(1),     // want `Add fails at run time: velox: testmodel.Environment: edge project: its key is on the testmodel.Environment row, ProjectID: set it with Set, or that column's handle, not Add, Remove or Clear`
		tm.Environments.Parent.Remove(1),   // want `Remove fails at run time: .* edge parent: its key is on the testmodel.Environment row, ParentID`
		tm.Environments.Children.Set(1),    // want `Set fails at run time: velox: testmodel.Environment: edge children: Set applies to an edge whose key is on the testmodel.Environment row; link this one with Add, Remove and Clear`
		tm.Environments.Deployments.Add(1), // want `Add fails at run time: velox: testmodel.Environment: edge deployments: its key testmodel.Deployment.EnvironmentID is not nullable, so a testmodel.Deployment always has an owner: set that column instead`
		tm.Environments.Project.Set(1),
		tm.Environments.Parent.Set(1),
		tm.Environments.Children.Add(1),
		tm.Environments.Children.Remove(1),
		tm.Environments.Children.Clear(),
		tm.Environments.Children.OrderBy(tm.Environments.ID.Asc()).MaxRows(3).Add(2),
	}
}

// Many-to-many edges take Add, Remove and Clear, not Set.
func through() []velox.Setter[tm.Paper] {
	return []velox.Setter[tm.Paper]{
		tm.Papers.Topics.Set("a"), // want `Set fails at run time: velox: testmodel.Paper: edge topics: Set applies to an edge whose key is on the testmodel.Paper row`
		tm.Papers.Topics.Add("a", "b"),
		tm.Papers.Topics.Remove("a"),
		tm.Papers.Topics.Clear(),
	}
}

// generated covers the kinds hgen declares.
func generated(ids []int64) []velox.Setter[hgen.Person] {
	return []velox.Setter[hgen.Person]{
		hgen.Persons.Spouse.Add(1), // want `Add fails at run time: velox: hgen.Person: edge spouse: a bidirectional one-to-one edge is set by Set, or its key's column handle, SpouseID, not by Add, Remove or Clear`
		hgen.Persons.Spouse.Set(1),
		hgen.Persons.Leaves.Clear(),   // want `Clear fails at run time: velox: hgen.Leaf: PersonID: missing required edge "Leaf.person"`
		hgen.Persons.Leaves.Remove(1), // want `Remove fails at run time: velox: hgen.Leaf: PersonID: missing required edge "Leaf.person"`
		hgen.Persons.Leaves.Remove(),
		hgen.Persons.Leaves.Add(1),
		hgen.Persons.Skills.Set(1), // want `Set fails at run time`
		hgen.Persons.Skills.Add(1), // want `Add fails at run time: velox: hgen.Person: edge skills: Add cannot fill the columns of hgen.PersonSkill that have no default; insert hgen.PersonSkill rows`
		hgen.Persons.Skills.Add(),
		hgen.Persons.Skills.Add(ids...),
		hgen.Persons.Skills.Remove(1),
		hgen.Persons.Pets.Set(1), // want `Set fails at run time`
		hgen.Persons.Pets.Add(1),
		hgen.Persons.Badges.Set(1), // want `Set fails at run time`
		hgen.Persons.Badges.Add(1),
		hgen.Persons.Leader.Clear(), // want `Clear fails at run time: .* its key is on the hgen.Person row, ID`
		hgen.Persons.Odd.Set(1),
		hgen.Persons.Odd.Add(1),
		hgen.Persons.Twin.Add(1),
		hgen.Persons.Ghost.Add(1),
	}
}

// Setters the check does not follow, or waived.
func unknown(r velox.Rel[tm.Environment, tm.Environment], hs tm.EnvironmentHandles, p *tm.EnvironmentHandles) []velox.Setter[tm.Environment] {
	d := tm.Environments.Descendants
	local := tm.EnvironmentHandles{}
	wrap := struct{ H tm.EnvironmentHandles }{}
	holder := func() struct{ H tm.EnvironmentHandles } { return wrap }
	return []velox.Setter[tm.Environment]{
		d.Add(1),
		r.Add(1),
		hs.Descendants.Add(1),
		p.Descendants.Add(1),
		local.Descendants.Add(1),
		wrap.H.Descendants.Add(1),
		holder().H.Descendants.Add(1),
		func() velox.Rel[tm.Environment, tm.Environment] { return d }().Add(1),
		tm.Environments.Descendants.Add(1), //velox:handle-ok a test of the refusal
	}
}

// Writes to handle variables of another package.
func writes(h tm.InvoiceHandles) {
	tm.Invoices = h                                   // want `assignment to tm.Invoices, velox-gen's handles of testmodel.Invoices: every statement that uses them reads the variable`
	tm.Invoices.Paid.I = 3                            // want `assignment to tm.Invoices.Paid.I`
	tm.Invoices.Paid.I++                              // want `assignment to tm.Invoices.Paid.I`
	tm.Invoices.Paid.I += 1                           // want `assignment to tm.Invoices.Paid.I`
	hgen.Persons.Spouse = hgen.Persons.Spouse.Where() // want `assignment to hgen.Persons.Spouse`
	for tm.Invoices.Paid.I = range 3 {                // want `assignment to tm.Invoices.Paid.I`
	}
	for _, tm.Invoices.Paid.I = range []int32{1} { // want `assignment to tm.Invoices.Paid.I`
	}
	//velox:handle-ok a test that restores it
	tm.Invoices = h

	// Not handles, or not the variable.
	hgen.Defaults.Name = "y"
	h.Paid.I = 2
	p := &tm.Invoices
	p.Paid.I = 4
	x, y := 1, 2
	x, y = y, x
	_, _ = x, y
	for i := range 2 {
		_ = i
	}
	var n int
	for n = range 2 {
	}
	_ = n
}
