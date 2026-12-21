// Package hgen is hand-written entities in velox-gen's shape, with the
// edge kinds the handles analyzer reads that the test model lacks.
package hgen

import "github.com/syssam/velox"

// Person has a bidirectional edge, edges keyed on either side, an edge
// schema Add cannot fill, and edges the check cannot settle.
type Person struct {
	ID       int64
	SpouseID *int64
	TeamID   int64
}

// Team is a target in this package.
type Team struct{ ID int64 }

// Pet holds a nullable key to its Person.
type Pet struct {
	ID      int64
	OwnerID *int64
}

// Skill is a target through PersonSkill.
type Skill struct{ ID int64 }

// PersonSkill is the edge schema of Person.Skills; Level has no default.
type PersonSkill struct {
	PersonID, SkillID int64
	Level             int
}

// Leaf holds a nullable key of a Required edge to its Person.
type Leaf struct {
	ID       int64
	PersonID *int64
}

// Badge's Descriptor is not a literal the check reads.
type Badge struct {
	ID      int64
	OwnerID int64
}

// Twice has two Descriptor literals, so the check knows neither.
type Twice struct{ ID int64 }

// PersonHandles is the type of Persons.
type PersonHandles struct {
	ID     velox.NumberCol[Person, int64]
	Spouse velox.Rel[Person, Person]
	Team   velox.Rel[Person, Team]
	Skills velox.Rel[Person, Skill]
	Pets   velox.Rel[Person, Pet]
	Badges velox.Rel[Person, Badge]
	Odd    velox.Rel[Person, Team]
	Leader velox.Rel[Person, Team]
	Twin   velox.Rel[Person, Twice]
	Ghost  velox.Rel[Person, Team]
	Far    velox.Rel[Person, Team]
	Leaves velox.Rel[Person, Leaf]
}

// Persons holds Person's handles.
var Persons = PersonHandles{ // want Persons:"Handles\\(Spouse:Add,Remove,Clear Team:Add,Remove,Clear Skills:Set,Add\\+keys Pets:Set Badges:Set Leader:Set,Add,Remove,Clear Far:Set Leaves:Set,Remove\\+keys,Clear\\)"
	ID:     velox.NumberCol[Person, int64]{I: 0},
	Spouse: velox.Rel[Person, Person]{I: 0},
	Team:   velox.Rel[Person, Team]{I: 1},
	Skills: velox.Rel[Person, Skill]{I: 2},
	Pets:   velox.Rel[Person, Pet]{I: 3},
	Badges: velox.Rel[Person, Badge]{I: 4},
	Odd:    velox.Rel[Person, Team]{I: 5},
	Leader: velox.Rel[Person, Team]{I: 6},
	Twin:   velox.Rel[Person, Twice]{I: 7},
	Ghost:  velox.Rel[Person, Team]{I: 10},
	Far:    velox.Rel[Person, Team]{I: 8},
	Leaves: velox.Rel[Person, Leaf]{I: 9},
}

// TeamHandles is the type of Teams.
type TeamHandles struct {
	ID velox.NumberCol[Team, int64]
}

// Teams holds Team's handles, and no edge.
var Teams = TeamHandles{ID: velox.NumberCol[Team, int64]{I: 0}} // want Teams:"Handles\\(\\)"

// TwiceHandles is the type of Twices.
type TwiceHandles struct {
	Back velox.Rel[Twice, Person]
}

// Twices holds an edge of an entity the check does not know.
var Twices = TwiceHandles{Back: velox.Rel[Twice, Person]{I: 0}} // want Twices:"Handles\\(\\)"

// Options is not handles: its field is not velox's.
type Options struct{ Name string }

// Defaults gets no fact.
var Defaults = Options{Name: "x"}

// Mixed gets no fact: one field is not velox's.
var Mixed = struct {
	ID   velox.NumberCol[Team, int64]
	Name string
}{ID: velox.NumberCol[Team, int64]{I: 0}, Name: "x"}

// odd is not a constant, so edge odd is not read.
var odd = 0

var (
	personMeta      velox.MetaOnce[Person]
	teamMeta        velox.MetaOnce[Team]
	petMeta         velox.MetaOnce[Pet]
	skillMeta       velox.MetaOnce[Skill]
	personSkillMeta velox.MetaOnce[PersonSkill]
	badgeMeta       velox.MetaOnce[Badge]
	twiceMeta       velox.MetaOnce[Twice]
	leafMeta        velox.MetaOnce[Leaf]
)

// VeloxMeta is called by velox.
func (*Person) VeloxMeta() *velox.Meta[Person] { return personMeta.Load(personDescriptor) }

// VeloxMeta is called by velox.
func (*Team) VeloxMeta() *velox.Meta[Team] { return teamMeta.Load(teamDescriptor) }

// VeloxMeta is called by velox.
func (*Pet) VeloxMeta() *velox.Meta[Pet] { return petMeta.Load(petDescriptor) }

// VeloxMeta is called by velox.
func (*Skill) VeloxMeta() *velox.Meta[Skill] { return skillMeta.Load(skillDescriptor) }

// VeloxMeta is called by velox.
func (*PersonSkill) VeloxMeta() *velox.Meta[PersonSkill] {
	return personSkillMeta.Load(personSkillDescriptor)
}

// VeloxMeta is called by velox.
func (*Badge) VeloxMeta() *velox.Meta[Badge] { return badgeMeta.Load(badgeDescriptor) }

// VeloxMeta is called by velox.
func (*Twice) VeloxMeta() *velox.Meta[Twice] { return twiceMeta.Load(twiceDescriptor) }

// VeloxMeta is called by velox.
func (*Leaf) VeloxMeta() *velox.Meta[Leaf] { return leafMeta.Load(leafDescriptor) }

// VeloxKey names the key's type.
func (*Leaf) VeloxKey(int64) {}

// VeloxKey names the key's type.
func (*Person) VeloxKey(int64) {}

// VeloxKey names the key's type.
func (*Team) VeloxKey(int64) {}

// VeloxKey names the key's type.
func (*Pet) VeloxKey(int64) {}

// VeloxKey names the key's type.
func (*Skill) VeloxKey(int64) {}

// VeloxKey names the key's type.
func (*Badge) VeloxKey(int64) {}

// VeloxKey names the key's type.
func (*Twice) VeloxKey(int64) {}

func personDescriptor() velox.Descriptor[Person] {
	return velox.Descriptor[Person]{
		Table: "persons",
		Columns: []velox.ColumnDescriptor{
			{Field: "ID", Name: "id"},
			{Field: "SpouseID", Name: "spouse_id"},
			{Field: "TeamID", Name: "team_id"},
		},
		PrimaryKey: []int{0},
		Edges: []velox.EdgeDescriptor{
			velox.EdgeBidi[Person]("spouse", 1, 0),
			velox.EdgeTo[Team]("team", 2, 0),
			velox.EdgeThrough[PersonSkill, Skill]("skills", 0, 0, 1, 0, 2),
			velox.EdgeTo[Pet]("pets", 0, 1),
			velox.EdgeTo[Badge]("badges", 0, 1),
			velox.EdgeTo[Team]("odd", odd, 0),
			velox.EdgeTo[Team]("leader", 0, 0),
			velox.EdgeTo[Twice]("twin", 7, 0),
			velox.EdgeTo[Team]("far", 0, 5),
			velox.EdgeTo[Leaf]("leaves", 0, 1),
		},
	}
}

func teamDescriptor() velox.Descriptor[Team] {
	return velox.Descriptor[Team]{Table: "teams", Columns: []velox.ColumnDescriptor{{Field: "ID", Name: "id"}}, PrimaryKey: []int{0}}
}

func petDescriptor() velox.Descriptor[Pet] {
	return velox.Descriptor[Pet]{
		Table:      "pets",
		Columns:    []velox.ColumnDescriptor{{Field: "ID", Name: "id"}, {Field: "OwnerID", Name: "owner_id", Nullable: false}},
		PrimaryKey: []int{0},
	}
}

func leafDescriptor() velox.Descriptor[Leaf] {
	return velox.Descriptor[Leaf]{
		Table:      "leaves",
		Columns:    []velox.ColumnDescriptor{{Field: "ID", Name: "id"}, {Field: "PersonID", Name: "person_id", RequiredEdge: "person"}},
		PrimaryKey: []int{0},
	}
}

func skillDescriptor() velox.Descriptor[Skill] {
	return velox.Descriptor[Skill]{Table: "skills", Columns: []velox.ColumnDescriptor{{Field: "ID", Name: "id"}}, PrimaryKey: []int{0}}
}

func personSkillDescriptor() velox.Descriptor[PersonSkill] {
	return velox.Descriptor[PersonSkill]{
		Table: "person_skills",
		Columns: []velox.ColumnDescriptor{
			{Field: "PersonID", Name: "person_id"},
			{Field: "SkillID", Name: "skill_id"},
			{Field: "Level", Name: "level"},
		},
		PrimaryKey: []int{0, 1},
	}
}

var badgeColumns = []velox.ColumnDescriptor{{Field: "ID", Name: "id"}, {Field: "OwnerID", Name: "owner_id"}}

func badgeDescriptor() velox.Descriptor[Badge] {
	return velox.Descriptor[Badge]{Table: "badges", Columns: badgeColumns, PrimaryKey: []int{0}}
}

func twiceDescriptor() velox.Descriptor[Twice] {
	if odd > 0 {
		return velox.Descriptor[Twice]{Table: "twices", Columns: []velox.ColumnDescriptor{{Field: "ID", Name: "id"}}, PrimaryKey: []int{0}}
	}
	return velox.Descriptor[Twice]{Table: "twices", Columns: []velox.ColumnDescriptor{{Field: "ID", Name: "id"}}, PrimaryKey: []int{0}}
}

// own writes the package's own handles, which is not reported, and calls
// a refused setter, which is.
func own() velox.Setter[Person] {
	Persons.ID.I = 1
	return Persons.Team.Add(1) // want `Add fails at run time: velox: hgen.Person: edge team: its key is on the hgen.Person row, TeamID: set it with Set, or that column's handle, not Add, Remove or Clear`
}

// Literals the check does not read as handles.
type (
	// Wrap holds a literal of a type that is not velox's.
	Wrap struct{ O Options }
	// List is not a struct.
	List []velox.NumberCol[Team, int64]
	// Odd2Handles holds a relation of an entity of no name, and one whose
	// index is not a constant.
	Odd2Handles struct {
		Anon velox.Rel[struct{ ID int64 }, Team]
		Var  velox.Rel[Person, Team]
		None velox.Rel[Person, Team]
	}
)

var (
	// Wrapped gets no fact.
	Wrapped = Wrap{O: Options{Name: "x"}}
	// Listed gets no fact.
	Listed = List{velox.NumberCol[Team, int64]{I: 0}}
	// Positional gets no fact.
	Positional = TeamHandles{velox.NumberCol[Team, int64]{I: 0}}
	// Empty gets no fact.
	Empty = TeamHandles{}
	// Odd2 has no refusal the check can tell.
	Odd2 = Odd2Handles{ // want Odd2:"Handles\\(\\)"
		Anon: velox.Rel[struct{ ID int64 }, Team]{I: 0},
		Var:  velox.Rel[Person, Team]{I: int32(odd)},
		None: velox.Rel[Person, Team]{},
	}
	// Called is not a literal.
	Called = own()
	// Two names, one value.
	Pair1, Pair2 = func() (int, int) { return 1, 2 }()
)

// Mapped is not a struct.
var Mapped = Dict{"id": {I: 0}}

// Dict is a map of handles.
type Dict map[string]velox.NumberCol[Team, int64]

var _ = TeamHandles{ID: velox.NumberCol[Team, int64]{I: 0}}

var edgeFns = []func() velox.EdgeDescriptor{nil}

func makeEdge() velox.EdgeDescriptor { return velox.EdgeDescriptor{} }

var unfilledCols = []int{2}

// The Descriptors below are not read; their entities need nothing else.
type (
	loose1 struct{ ID int64 }
	loose2 struct{ ID int64 }
	loose3 struct{ ID int64 }
	loose5 struct{ ID int64 }
	loose6 struct{ ID int64 }
	loose7 struct{ ID int64 }
	loose8 struct{ ID int64 }
	loose9 struct{ ID int64 }
)

var pk = []int{0}

func looseDescriptors() []any {
	return []any{
		velox.Descriptor[loose1]{PrimaryKey: pk},
		velox.Descriptor[loose2]{PrimaryKey: []int{odd}},
		velox.Descriptor[loose3]{Columns: []velox.ColumnDescriptor{badgeColumns[0]}},
		velox.Descriptor[loose5]{Columns: []velox.ColumnDescriptor{{Field: "ID", Nullable: odd > 0}}},
		velox.Descriptor[loose6]{Columns: []velox.ColumnDescriptor{{Name: "id"}}},
		velox.Descriptor[loose9]{Columns: []velox.ColumnDescriptor{{Field: "ID", RequiredEdge: Defaults.Name}}},
		velox.Descriptor[loose7]{
			Columns: []velox.ColumnDescriptor{{Field: "ID", Name: "id", Nullable: true}},
			Edges: []velox.EdgeDescriptor{
				makeEdge(),
				edgeFns[0](),
				func() velox.EdgeDescriptor { return makeEdge() }(),
				velox.EdgeDescriptor{},
				velox.EdgeThrough[PersonSkill, Skill]("skills", odd, 0, 1, 0),
				velox.EdgeThrough[PersonSkill, Skill]("skills", 0, 0, 1, 0, unfilledCols...),
				velox.Via(velox.EdgeTo[Team]("x", odd, 0), false),
			},
		},
	}
}

// looseGeneric's Descriptor has edges to type parameters, which the check
// does not read.
func looseGeneric[T, J any, PT velox.Entity[T], PJ velox.Entity[J]]() any {
	return velox.Descriptor[loose8]{
		Columns:    []velox.ColumnDescriptor{{Field: "ID", Name: "id"}},
		PrimaryKey: []int{0},
		Edges: []velox.EdgeDescriptor{
			velox.EdgeTo[T, PT]("to", 0, 0),
			velox.EdgeBidi[T, PT]("bidi", 0, 0),
			velox.EdgeThrough[J, Team, PJ, *Team]("join", 0, 0, 1, 0),
			velox.EdgeThrough[PersonSkill, T, *PersonSkill, PT]("target", 0, 0, 1, 0),
		},
	}
}
