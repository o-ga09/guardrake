package sample

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestOffset(t *testing.T) {
	if d := cmp.Diff(20, Offset(3, 10)); d != "" {
		t.Fatal(d)
	}
}
