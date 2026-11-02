package fakes_test

import (
	"testing"

	"github.com/aleemkin/reka-core/internal/testkit/fakes"
)

func TestFakeIDGen(t *testing.T) {
	fake := fakes.NewFakeIDGen("test_")
	id1 := fake.NewID()
	id2 := fake.NewID()
	id3 := fake.NewID()

	if id1 != "test_0001" || id2 != "test_0002" || id3 != "test_0003" {
		t.Fatalf("unexpected fake IDs: %s, %s, %s", id1, id2, id3)
	}
}
