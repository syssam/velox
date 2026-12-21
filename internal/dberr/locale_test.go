package dberr_test

import (
	"testing"

	"github.com/go-sql-driver/mysql"
	"github.com/syssam/velox/internal/dberr"
	"github.com/syssam/velox/veloxtype"
)

// TestConstraintNameUnderAnotherLanguage: a MySQL server with
// lc_messages=de_DE reports a duplicate key in German; the kind comes from
// the number, and the key's name is still read.
func TestConstraintNameUnderAnotherLanguage(t *testing.T) {
	err := &mysql.MySQLError{Number: 1062, SQLState: [5]byte{'2', '3', '0', '0', '0'},
		Message: "Doppelter Eintrag 'a' für Schlüssel 'p.p_code_uq'"}
	ce := dberr.Constraint("P", err)
	if ce == nil || ce.Kind != veloxtype.ConstraintUnique {
		t.Fatalf("Constraint = %+v, want a unique violation", ce)
	}
	if ce.Constraint != "p_code_uq" {
		t.Errorf("Constraint name %q, want p_code_uq", ce.Constraint)
	}
}

// TestDuplicateKeyInEveryLanguage: MySQL 8.4's 1062 in each lc_messages
// language it ships, of a value that holds an apostrophe, as the server
// wrote them. The key is the message's last quoted word in every one, so
// the value's quote does not move it.
func TestDuplicateKeyInEveryLanguage(t *testing.T) {
	for _, msg := range []string{
		"Zvojený klíč 'O'Brien x' (číslo klíče 'dupk.dupk_name')",
		"Ens værdier 'O'Brien x' for indeks 'dupk.dupk_name'",
		"Dubbele ingang 'O'Brien x' voor zoeksleutel 'dupk.dupk_name'",
		"Kattuv väärtus 'O'Brien x' võtmele 'dupk.dupk_name'",
		"Duplicata du champ 'O'Brien x' pour la clef 'dupk.dupk_name'",
		"Doppelter Eintrag 'O'Brien x' für Schlüssel 'dupk.dupk_name'",
		"Διπλή εγγραφή 'O'Brien x' για το κλειδί 'dupk.dupk_name'",
		"Duplikalt bejegyzes 'O'Brien x' a 'dupk.dupk_name' kulcs szerint.",
		"Valore duplicato 'O'Brien x' per la chiave 'dupk.dupk_name'",
		"'O'Brien x' は索引 'dupk.dupk_name' で重複しています。",
		"중복된 입력 값 'O'Brien x': key 'dupk.dupk_name'",
		"Like verdier 'O'Brien x' for nøkkel 'dupk.dupk_name'",
		"Powtórzone wystąpienie 'O'Brien x' dla klucza 'dupk.dupk_name'",
		"Entrada 'O'Brien x' duplicada para a chave 'dupk.dupk_name'",
		"Cimpul 'O'Brien x' e duplicat pentru cheia 'dupk.dupk_name'",
		"Дублирующаяся запись 'O'Brien x' по ключу 'dupk.dupk_name'",
		"Dupliran unos 'O'Brien x' za ključ 'dupk.dupk_name'",
		"Opakovaný kľúč 'O'Brien x' (číslo kľúča 'dupk.dupk_name')",
		"Entrada duplicada 'O'Brien x' para la clave 'dupk.dupk_name'",
		"Dublett 'O'Brien x' för nyckel 'dupk.dupk_name'",
		"Дублюючий запис 'O'Brien x' для ключа 'dupk.dupk_name'",
	} {
		err := &mysql.MySQLError{Number: 1062, SQLState: [5]byte{'2', '3', '0', '0', '0'}, Message: msg}
		if ce := dberr.Constraint("P", err); ce == nil || ce.Constraint != "dupk_name" {
			t.Errorf("%s: %+v, want dupk_name", msg, ce)
		}
	}
}
