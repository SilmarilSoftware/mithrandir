package chat

import (
	"slices"
	"testing"
)

func TestAliasIfHandsOutOnlyWhatIsKept(t *testing.T) {
	a := NewAliases("x")
	var offered []int
	offer := func(keep bool) func(int) bool {
		return func(n int) bool { offered = append(offered, n); return keep }
	}

	if a.AliasIf("y", offer(false)) {
		t.Error("a refused alias was reported as kept")
	}
	if !a.AliasIf("z", offer(true)) {
		t.Error("a kept alias was reported as refused")
	}
	if !a.AliasIf("x", offer(true)) {
		t.Error("an existing alias was reported as refused")
	}
	if got, want := offered, []int{2, 2, 1}; !slices.Equal(got, want) {
		t.Errorf("offered aliases = %v, want %v", got, want)
	}
	if got, want := a.IDs(), []string{"x", "z"}; !slices.Equal(got, want) {
		t.Errorf("ids = %v, want %v", got, want)
	}
}
