package candidates

import (
	"reflect"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
)

func TestConsolidate(t *testing.T) {
	lib := Library{
		Items: []Item{
			film("Harbor Watch", 1988), film("Harbor Watch 2", 1990), film("Harbor Watch III", 1993),
			film("Moon Lantern", 2001), film("Moon Lantern 2", 2002), film("Moon Lantern 3", 2003),
			film("Crossing", 1996), film("Low Tide", 2005), film("Night Ferry", 2016), film("Salt Road", 2018),
		},
		Collections: []Collection{{ID: "c1", Title: "Moon Lantern Saga", Items: []string{"Moon Lantern", "Moon Lantern 2", "Moon Lantern 3"}}},
		Existing:    []Existing{{Items: []string{"Crossing", "Low Tide"}}},
	}
	harbor := []string{"Harbor Watch", "Harbor Watch 2", "Harbor Watch III"}
	series := func(title string, items ...string) Kept { return Kept{proposals.TypeSeries, title, items} }
	director := func(title string, items ...string) Kept { return Kept{proposals.TypeDirector, title, items} }
	studio := func(title string, items ...string) Kept { return Kept{proposals.TypeStudio, title, items} }
	tests := []struct {
		name string
		kept []Kept
		want []Staged
	}{
		{"results that differ all stay, in the order given", []Kept{
			studio("Tidewater Films", "Low Tide", "Night Ferry", "Salt Road"),
			series("Harbor Watch", harbor...),
		}, []Staged{{Index: 0, Items: []string{"Low Tide", "Night Ferry", "Salt Road"}}, {Index: 1, Items: harbor}}},

		{"the same name and type is one collection with the items of both", []Kept{
			series("The Harbor Watch Films", "Harbor Watch III"),
			series("Harbor Watch Collection", "Harbor Watch", "Harbor Watch 2"),
		}, []Staged{{Index: 1, Items: []string{"Harbor Watch", "Harbor Watch 2", "Harbor Watch III"}}}},

		{"the same name with another type is dropped, not merged", []Kept{
			studio("Harbor Watch Movies", "Night Ferry", "Salt Road", "Crossing", "Low Tide"),
			series("Harbor Watch", harbor...),
		}, []Staged{{Index: 1, Items: harbor}}},

		{"a result named for a Plex collection is dropped", []Kept{
			director("The Moon Lantern Collection", "Crossing", "Night Ferry", "Salt Road"),
		}, nil},

		{"a result trimmed into a series is dropped, whatever the order", []Kept{
			director("Ada Fixture", "Harbor Watch", "Harbor Watch 2"),
			series("Harbor Watch", harbor...),
		}, []Staged{{Index: 1, Items: harbor}}},

		{"a result that holds a series and more stays", []Kept{
			series("Harbor Watch", "Harbor Watch", "Harbor Watch 2"),
			director("Ada Fixture", "Harbor Watch", "Harbor Watch 2", "Night Ferry", "Salt Road"),
		}, []Staged{{Index: 0, Items: []string{"Harbor Watch", "Harbor Watch 2"}}, {Index: 1, Items: []string{"Harbor Watch", "Harbor Watch 2", "Night Ferry", "Salt Road"}}}},

		{"a director inside a studio is a different way to browse", []Kept{
			studio("Tidewater Films", "Low Tide", "Night Ferry", "Salt Road", "Harbor Watch"),
			director("Eli Double", "Night Ferry", "Salt Road", "Harbor Watch"),
		}, []Staged{{Index: 0, Items: []string{"Low Tide", "Night Ferry", "Salt Road", "Harbor Watch"}}, {Index: 1, Items: []string{"Night Ferry", "Salt Road", "Harbor Watch"}}}},

		{"a result trimmed down to what the library has is dropped", []Kept{
			director("Cora Mock", "Moon Lantern", "Moon Lantern 2", "Moon Lantern 3"),
			series("Lanterns", "Moon Lantern", "Moon Lantern 2"),
			director("Dev Sample", "Crossing", "Low Tide"),
			director("Dev Sample and friends", "Crossing", "Low Tide", "Moon Lantern", "Salt Road"),
		}, []Staged{{Index: 3, Items: []string{"Crossing", "Low Tide", "Moon Lantern", "Salt Road"}}}},

		{"titles that name nothing are not the same name", []Kept{
			series("The Collection", harbor...),
			series("Movies", "Night Ferry", "Salt Road"),
		}, []Staged{{Index: 0, Items: harbor}, {Index: 1, Items: []string{"Night Ferry", "Salt Road"}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Consolidate(tt.kept, lib); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Consolidate = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestConsolidateAddsToProposalsInReview(t *testing.T) {
	lib := Library{
		Items: []Item{
			film("Harbor Watch", 1988), film("Harbor Watch 2", 1990), film("Harbor Watch III", 1993), film("Harbor Watch 4", 1999),
			film("Crossing", 1996), film("Low Tide", 2005), film("Night Ferry", 2016), film("Salt Road", 2018),
		},
		Existing: []Existing{
			{ID: "harbor", Type: proposals.TypeSeries, Title: "Harbor Watch", Open: true, Items: []string{"Harbor Watch", "Harbor Watch 2"}},
			{ID: "dev", Type: proposals.TypeDirector, Title: "Dev Sample Films", Open: true, Items: []string{"Crossing", "Low Tide"}},
			{ID: "rejected", Type: proposals.TypeStudio, Title: "Tidewater Films", Items: []string{"Low Tide", "Night Ferry"}},
		},
	}
	tests := []struct {
		name string
		kept []Kept
		want []Staged
	}{
		{"a result that grew from a proposal in review adds its new films to it", []Kept{
			{proposals.TypeSeries, "The Harbor Watch Saga", []string{"Harbor Watch", "Harbor Watch 2", "Harbor Watch III"}},
		}, []Staged{{Index: 0, Items: []string{"Harbor Watch III"}, Into: "harbor"}}},

		{"a result named like a proposal in review adds its films to it", []Kept{
			{proposals.TypeDirector, "Films of Dev Sample", []string{"Night Ferry", "Salt Road", "Harbor Watch 4"}},
		}, []Staged{{Index: 0, Items: []string{"Night Ferry", "Salt Road", "Harbor Watch 4"}, Into: "dev"}}},

		{"universe and series are the same kind", []Kept{
			{proposals.TypeUniverse, "Harbor", []string{"Harbor Watch", "Harbor Watch 2", "Harbor Watch 4"}},
		}, []Staged{{Index: 0, Items: []string{"Harbor Watch 4"}, Into: "harbor"}}},

		{"two results for one proposal add each film once", []Kept{
			{proposals.TypeSeries, "Harbor Watch", []string{"Harbor Watch III", "Harbor Watch 4"}},
			{proposals.TypeSeries, "Harbor", []string{"Harbor Watch", "Harbor Watch 2", "Harbor Watch III"}},
		}, []Staged{{Index: 0, Items: []string{"Harbor Watch 4"}, Into: "harbor"}, {Index: 1, Items: []string{"Harbor Watch III"}, Into: "harbor"}}},

		{"a result with nothing new for its proposal is not staged", []Kept{
			{proposals.TypeSeries, "Harbor Watch", []string{"Harbor Watch 2", "Harbor Watch"}},
		}, nil},

		{"a proposal of another type takes no films", []Kept{
			{proposals.TypeDirector, "Ada Fixture", []string{"Harbor Watch", "Harbor Watch 2", "Night Ferry", "Salt Road"}},
		}, []Staged{{Index: 0, Items: []string{"Harbor Watch", "Harbor Watch 2", "Night Ferry", "Salt Road"}}}},

		{"a proposal that is no longer in review takes no films", []Kept{
			{proposals.TypeStudio, "Tidewater Films", []string{"Low Tide", "Night Ferry", "Salt Road", "Crossing"}},
		}, []Staged{{Index: 0, Items: []string{"Low Tide", "Night Ferry", "Salt Road", "Crossing"}}}},

		{"a result inside what was just added to is dropped", []Kept{
			{proposals.TypeSeries, "Harbor Watch", []string{"Harbor Watch", "Harbor Watch 2", "Harbor Watch III", "Harbor Watch 4"}},
			{proposals.TypeDirector, "Ben Stub", []string{"Harbor Watch III", "Harbor Watch 4"}},
		}, []Staged{{Index: 0, Items: []string{"Harbor Watch III", "Harbor Watch 4"}, Into: "harbor"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Consolidate(tt.kept, lib); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Consolidate = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestNameKey(t *testing.T) {
	same := [][]string{
		{"Hayao Miyazaki Films", "Films of Hayao Miyazaki", "Directed by Hayao Miyazaki", "The Hayao Miyazaki Collection"},
		{"Final Fantasy Universe", "Final Fantasy Collection", "Final Fantasy"},
		{"Movies", "The Collection", ""},
	}
	for _, names := range same {
		for _, n := range names[1:] {
			if nameKey(n) != nameKey(names[0]) {
				t.Errorf("nameKey(%q) = %q, want it equal to nameKey(%q) = %q", n, nameKey(n), names[0], nameKey(names[0]))
			}
		}
	}
	if nameKey("Evangelion") == nameKey("Rebuild of Evangelion") {
		t.Error("nameKey makes Evangelion and Rebuild of Evangelion the same name")
	}
}
