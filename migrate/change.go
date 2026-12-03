package migrate

import (
	"fmt"
	"slices"
	"strings"
)

// A Change is one step of a migration. A caller tells them apart by Kind, and
// reads what each acts on through Target and String.
type Change interface {
	Kind() Kind
	// Target is the object it acts on, by its name when the change runs: a
	// table, or an enum type's ref for the enum changes.
	Target() TableRef
	// String is the change in one line: its kind and the object it acts
	// on, as in "add-column users.email" or "rename-table users → accounts".
	String() string
	isChange()
}

// A Kind names a change in text and in file names. Its values are the Kind
// constants.
type Kind string

// The Kinds of a Change.
const (
	// KindCreateTable is "create-table".
	KindCreateTable Kind = "create-table"
	// KindDropTable is "drop-table".
	KindDropTable Kind = "drop-table"
	// KindRenameTable is "rename-table".
	KindRenameTable Kind = "rename-table"
	// KindAddColumn is "add-column".
	KindAddColumn Kind = "add-column"
	// KindDropColumn is "drop-column".
	KindDropColumn Kind = "drop-column"
	// KindRenameColumn is "rename-column".
	KindRenameColumn Kind = "rename-column"
	// KindAlterColumn is "alter-column".
	KindAlterColumn Kind = "alter-column"
	// KindRenameSequence is "rename-sequence".
	KindRenameSequence Kind = "rename-sequence"
	// KindAddIndex is "add-index".
	KindAddIndex Kind = "add-index"
	// KindDropIndex is "drop-index".
	KindDropIndex Kind = "drop-index"
	// KindRenameIndex is "rename-index".
	KindRenameIndex Kind = "rename-index"
	// KindAddForeignKey is "add-foreign-key".
	KindAddForeignKey Kind = "add-foreign-key"
	// KindDropForeignKey is "drop-foreign-key".
	KindDropForeignKey Kind = "drop-foreign-key"
	// KindAddCheck is "add-check".
	KindAddCheck Kind = "add-check"
	// KindDropCheck is "drop-check".
	KindDropCheck Kind = "drop-check"
	// KindRenameConstraint is "rename-constraint".
	KindRenameConstraint Kind = "rename-constraint"
	// KindSetTableComment is "set-table-comment".
	KindSetTableComment Kind = "set-table-comment"
	// KindSetTableCollation is "set-table-collation".
	KindSetTableCollation Kind = "set-table-collation"
	// KindCreateEnum is "create-enum".
	KindCreateEnum Kind = "create-enum"
	// KindDropEnum is "drop-enum".
	KindDropEnum Kind = "drop-enum"
	// KindRenameEnum is "rename-enum".
	KindRenameEnum Kind = "rename-enum"
	// KindAlterEnum is "alter-enum".
	KindAlterEnum Kind = "alter-enum"
	// KindAlterPrimaryKey is "alter-primary-key". Drift alone gives it; no
	// plan holds it.
	KindAlterPrimaryKey Kind = "alter-primary-key"
)

// A columnMask is the set of what an alterColumn changes.
type columnMask uint8

// The columnMask bits, one per part of a column an alterColumn changes.
const (
	columnType columnMask = 1 << iota
	columnNullable
	columnDefault
	columnIdentity // Identity, and Sequence with it
	columnComment
)

// String is the names of the set bits, joined by "|" in the order
// "type|nullable|default|identity|comment"; "0" for none.
func (c columnMask) String() string {
	if c == 0 {
		return "0"
	}
	var parts []string
	for i, name := range [...]string{"type", "nullable", "default", "identity", "comment"} {
		if bit := columnMask(1) << i; c&bit != 0 {
			parts = append(parts, name)
			c &^= bit
		}
	}
	if c != 0 {
		parts = append(parts, fmt.Sprintf("%#x", uint8(c)))
	}
	return strings.Join(parts, "|")
}

// createTable creates a table, with its indexes, checks and foreign keys.
type createTable struct{ Table Table }

// dropTable drops a table; Table is as in from.
type dropTable struct{ Table Table }

// renameTable renames a table.
type renameTable struct{ From, To TableRef }

// addColumn adds a column.
type addColumn struct {
	Table  TableRef
	Column Column
}

// dropColumn drops a column.
type dropColumn struct {
	Table  TableRef
	Column Column
}

// renameColumn renames a column.
type renameColumn struct {
	Table    TableRef
	From, To string
}

// alterColumn changes what What names of a column, From, to To's.
type alterColumn struct {
	Table    TableRef
	From, To Column
	What     columnMask
}

// renameSequence renames the PostgreSQL sequence a column owns.
type renameSequence struct {
	Table            TableRef
	Column, From, To string
}

// addIndex adds an index.
type addIndex struct {
	Table TableRef
	Index Index
}

// dropIndex drops an index.
type dropIndex struct {
	Table TableRef
	Index Index
}

// renameIndex renames an index.
type renameIndex struct {
	Table    TableRef
	From, To string
	def      string // the label of an unnamed source, From "", by its definition
}

// addForeignKey adds a foreign key.
type addForeignKey struct {
	Table      TableRef
	ForeignKey ForeignKey
}

// dropForeignKey drops a foreign key.
type dropForeignKey struct {
	Table      TableRef
	ForeignKey ForeignKey
}

// addCheck adds a check.
type addCheck struct {
	Table TableRef
	Check Check
}

// dropCheck drops a check.
type dropCheck struct {
	Table TableRef
	Check Check
}

// renameConstraint renames a primary key, a foreign key or a check.
type renameConstraint struct {
	Table    TableRef
	From, To string
	def      string // the label of an unnamed source, From "", by its definition
}

// setTableComment changes a table's comment.
type setTableComment struct {
	Table    TableRef
	From, To string
}

// setTableCollation changes a MySQL table's collation.
type setTableCollation struct {
	Table    TableRef
	From, To string
}

// createEnum creates a PostgreSQL enum type.
type createEnum struct{ Enum Enum }

// dropEnum drops a PostgreSQL enum type.
type dropEnum struct{ Enum Enum }

// renameEnum renames a PostgreSQL enum type; the refs are the type's schema
// and name.
type renameEnum struct{ From, To TableRef }

// alterEnum changes a PostgreSQL enum type's values: it adds values, or
// reorders or removes them.
type alterEnum struct{ From, To Enum }

// alterPrimaryKey changes a table's primary key, its columns or whether it
// is named. Diff refuses such a change, so only Drift gives it, and Render
// refuses it: a primary key is changed by hand.
type alterPrimaryKey struct {
	Table            TableRef
	From, To         []string // the key's columns, none for no key
	FromName, ToName string
}

// DiffOptions are the renames Diff cannot see.
type DiffOptions struct {
	RenameTables  map[TableRef]TableRef // a table of from → its name in to
	RenameColumns map[ColumnRef]string  // a column of from (its table by from's name) → its name in to
}

func (e *Enum) ref() TableRef { return TableRef{Schema: e.Schema, Name: e.Name} }

// Kind is KindCreateTable.
func (createTable) Kind() Kind { return KindCreateTable }

// Kind is KindDropTable.
func (dropTable) Kind() Kind { return KindDropTable }

// Kind is KindRenameTable.
func (renameTable) Kind() Kind { return KindRenameTable }

// Kind is KindAddColumn.
func (addColumn) Kind() Kind { return KindAddColumn }

// Kind is KindDropColumn.
func (dropColumn) Kind() Kind { return KindDropColumn }

// Kind is KindRenameColumn.
func (renameColumn) Kind() Kind { return KindRenameColumn }

// Kind is KindAlterColumn.
func (alterColumn) Kind() Kind { return KindAlterColumn }

// Kind is KindRenameSequence.
func (renameSequence) Kind() Kind { return KindRenameSequence }

// Kind is KindAddIndex.
func (addIndex) Kind() Kind { return KindAddIndex }

// Kind is KindDropIndex.
func (dropIndex) Kind() Kind { return KindDropIndex }

// Kind is KindRenameIndex.
func (renameIndex) Kind() Kind { return KindRenameIndex }

// Kind is KindAddForeignKey.
func (addForeignKey) Kind() Kind { return KindAddForeignKey }

// Kind is KindDropForeignKey.
func (dropForeignKey) Kind() Kind { return KindDropForeignKey }

// Kind is KindAddCheck.
func (addCheck) Kind() Kind { return KindAddCheck }

// Kind is KindDropCheck.
func (dropCheck) Kind() Kind { return KindDropCheck }

// Kind is KindRenameConstraint.
func (renameConstraint) Kind() Kind { return KindRenameConstraint }

// Kind is KindSetTableComment.
func (setTableComment) Kind() Kind { return KindSetTableComment }

// Kind is KindSetTableCollation.
func (setTableCollation) Kind() Kind { return KindSetTableCollation }

// Kind is KindCreateEnum.
func (createEnum) Kind() Kind { return KindCreateEnum }

// Kind is KindDropEnum.
func (dropEnum) Kind() Kind { return KindDropEnum }

// Kind is KindRenameEnum.
func (renameEnum) Kind() Kind { return KindRenameEnum }

// Kind is KindAlterEnum.
func (alterEnum) Kind() Kind { return KindAlterEnum }

// Kind is KindAlterPrimaryKey.
func (alterPrimaryKey) Kind() Kind { return KindAlterPrimaryKey }

// Target is the table it creates.
func (c createTable) Target() TableRef { return c.Table.Ref() }

// Target is the table it drops.
func (c dropTable) Target() TableRef { return c.Table.Ref() }

// Target is the table's new name.
func (c renameTable) Target() TableRef { return c.To }

// Target is the table it adds the column to.
func (c addColumn) Target() TableRef { return c.Table }

// Target is the table it drops the column from.
func (c dropColumn) Target() TableRef { return c.Table }

// Target is the column's table.
func (c renameColumn) Target() TableRef { return c.Table }

// Target is the column's table.
func (c alterColumn) Target() TableRef { return c.Table }

// Target is the column's table.
func (c renameSequence) Target() TableRef { return c.Table }

// Target is the index's table.
func (c addIndex) Target() TableRef { return c.Table }

// Target is the index's table.
func (c dropIndex) Target() TableRef { return c.Table }

// Target is the index's table.
func (c renameIndex) Target() TableRef { return c.Table }

// Target is the foreign key's table.
func (c addForeignKey) Target() TableRef { return c.Table }

// Target is the foreign key's table.
func (c dropForeignKey) Target() TableRef { return c.Table }

// Target is the check's table.
func (c addCheck) Target() TableRef { return c.Table }

// Target is the check's table.
func (c dropCheck) Target() TableRef { return c.Table }

// Target is the constraint's table.
func (c renameConstraint) Target() TableRef { return c.Table }

// Target is the table whose comment it sets.
func (c setTableComment) Target() TableRef { return c.Table }

// Target is the table whose collation it sets.
func (c setTableCollation) Target() TableRef { return c.Table }

// Target is the enum type's ref.
func (c createEnum) Target() TableRef { return c.Enum.ref() }

// Target is the enum type's ref.
func (c dropEnum) Target() TableRef { return c.Enum.ref() }

// Target is the enum type's new ref.
func (c renameEnum) Target() TableRef { return c.To }

// Target is the enum type's ref.
func (c alterEnum) Target() TableRef { return c.To.ref() }

// Target is the key's table.
func (c alterPrimaryKey) Target() TableRef { return c.Table }

func (createTable) isChange()       {}
func (dropTable) isChange()         {}
func (renameTable) isChange()       {}
func (addColumn) isChange()         {}
func (dropColumn) isChange()        {}
func (renameColumn) isChange()      {}
func (alterColumn) isChange()       {}
func (renameSequence) isChange()    {}
func (addIndex) isChange()          {}
func (dropIndex) isChange()         {}
func (renameIndex) isChange()       {}
func (addForeignKey) isChange()     {}
func (dropForeignKey) isChange()    {}
func (addCheck) isChange()          {}
func (dropCheck) isChange()         {}
func (renameConstraint) isChange()  {}
func (setTableComment) isChange()   {}
func (setTableCollation) isChange() {}
func (createEnum) isChange()        {}
func (dropEnum) isChange()          {}
func (renameEnum) isChange()        {}
func (alterEnum) isChange()         {}
func (alterPrimaryKey) isChange()   {}

// String is "<kind> <object>": the object is the table, "<table>.<column>",
// "<table>.<index or constraint>" or the enum type, as named when the change
// runs. A rename adds " → <new name>", an alter-column " (<What>)", a
// sequence rename " (<from> → <to>)" after its column, and an alter-enum
// " (<from values> → <to values>)".
func (c createTable) String() string { return kindOf(c, c.Table.Ref().String()) }

// String is "drop-table <table>".
func (c dropTable) String() string { return kindOf(c, c.Table.Ref().String()) }

// String is "rename-table <from> → <to>".
func (c renameTable) String() string { return kindOf(c, c.From.String()+" → "+c.To.String()) }

// String is "add-column <table>.<column>".
func (c addColumn) String() string { return kindOf(c, objectOn(c.Table, c.Column.Name)) }

// String is "drop-column <table>.<column>".
func (c dropColumn) String() string { return kindOf(c, objectOn(c.Table, c.Column.Name)) }

// String is "rename-column <table>.<from> → <to>".
func (c renameColumn) String() string { return kindOf(c, objectOn(c.Table, c.From)+" → "+c.To) }

// String is "alter-column <table>.<column> (<What>)".
func (c alterColumn) String() string {
	return kindOf(c, objectOn(c.Table, c.To.Name)+" ("+c.What.String()+")")
}

// String is "add-index <table>.<index>".
func (c addIndex) String() string { return kindOf(c, indexObject(c.Table, c.Index)) }

// String is "drop-index <table>.<index>".
func (c dropIndex) String() string { return kindOf(c, indexObject(c.Table, c.Index)) }

// String is "rename-index <table>.<from> → <to>".
func (c renameIndex) String() string {
	return kindOf(c, objectOn(c.Table, source(c.From, c.def))+" → "+c.To)
}

// String is "add-foreign-key <table>.<constraint>".
func (c addForeignKey) String() string { return kindOf(c, keyObject(c.Table, c.ForeignKey)) }

// String is "drop-foreign-key <table>.<constraint>".
func (c dropForeignKey) String() string { return kindOf(c, keyObject(c.Table, c.ForeignKey)) }

// String is "add-check <table>.<constraint>".
func (c addCheck) String() string { return kindOf(c, checkObject(c.Table, c.Check)) }

// String is "drop-check <table>.<constraint>".
func (c dropCheck) String() string { return kindOf(c, checkObject(c.Table, c.Check)) }

// String is "rename-constraint <table>.<from> → <to>".
func (c renameConstraint) String() string {
	return kindOf(c, objectOn(c.Table, source(c.From, c.def))+" → "+c.To)
}

// String is "set-table-comment <table>".
func (c setTableComment) String() string { return kindOf(c, c.Table.String()) }

// String is "set-table-collation <table>".
func (c setTableCollation) String() string { return kindOf(c, c.Table.String()) }

// String is "create-enum <type>".
func (c createEnum) String() string { return kindOf(c, c.Enum.ref().String()) }

// String is "drop-enum <type>".
func (c dropEnum) String() string { return kindOf(c, c.Enum.ref().String()) }

// String is "rename-enum <from> → <to>".
func (c renameEnum) String() string { return kindOf(c, c.From.String()+" → "+c.To.String()) }

// String is "rename-sequence <table>.<column> (<from> → <to>)".
func (c renameSequence) String() string {
	return kindOf(c, objectOn(c.Table, c.Column)+" ("+c.From+" → "+c.To+")")
}

// String is "alter-enum <type> (<from values> → <to values>)".
func (c alterEnum) String() string {
	return kindOf(c, c.To.ref().String()+" ("+strings.Join(c.From.Values, ", ")+" → "+strings.Join(c.To.Values, ", ")+")")
}

// String is "alter-primary-key <table> (<from> → <to>)": each side is the
// key's columns, or "none"; when the columns are one, each side is the key's
// name, or "no name".
func (c alterPrimaryKey) String() string {
	side := func(cols []string, name string) string {
		switch {
		case !slices.Equal(c.From, c.To) && len(cols) == 0:
			return "none"
		case !slices.Equal(c.From, c.To):
			return strings.Join(cols, ", ")
		case name == "":
			return "no name"
		}
		return name
	}
	return kindOf(c, c.Table.String()+" ("+side(c.From, c.FromName)+" → "+side(c.To, c.ToName)+")")
}

func kindOf(c Change, object string) string { return string(c.Kind()) + " " + object }

// source is a rename's from name, or def, the label of an unnamed source.
func source(from, def string) string {
	if from == "" {
		return def
	}
	return from
}

// objectOn is "<table>.<name>".
func objectOn(t TableRef, name string) string { return t.String() + "." + name }
