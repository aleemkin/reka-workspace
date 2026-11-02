package db

import "testing"

func TestRebindProtectsLiteralsAndComments(t *testing.T) {
	query := "SELECT ?, '?', \"?\", $$?$$, $body$?$body$ /* ? /* ? */ ? */ -- ?\n WHERE id=? AND note='it''s ?'"
	want := "SELECT $1, '?', \"?\", $$?$$, $body$?$body$ /* ? /* ? */ ? */ -- ?\n WHERE id=$2 AND note='it''s ?'"
	if got := Rebind(query); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}
