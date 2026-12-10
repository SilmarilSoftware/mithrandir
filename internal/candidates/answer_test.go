package candidates

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
)

func TestValidate(t *testing.T) {
	items := []Item{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	valid := Answer{Keep: true, Members: []int{3, 1}, Title: "  Harbor Watch  ", Type: "series", Reason: "Numbered sequels. "}
	tests := []struct {
		name    string
		answer  func(a *Answer)
		want    Verdict
		wantErr string
	}{
		{name: "kept", answer: func(*Answer) {},
			want: Verdict{Keep: true, Items: []string{"c", "a"}, Title: "Harbor Watch", Type: proposals.TypeSeries, Reason: "Numbered sequels."}},
		{name: "dropped needs nothing else", answer: func(a *Answer) { *a = Answer{Reason: "coincidence", Members: []int{9}} },
			want: Verdict{Reason: "coincidence"}},
		{name: "universe is the same kind as series", answer: func(a *Answer) { a.Type = "universe" },
			want: Verdict{Keep: true, Items: []string{"c", "a"}, Title: "Harbor Watch", Type: proposals.TypeSeries, Reason: "Numbered sequels."}},
		{name: "kept as another type is a drop", answer: func(a *Answer) { a.Type = "director" },
			want: Verdict{Reason: "Kept as a director collection, which is not the series it was asked about. Numbered sequels."}},
		{name: "unknown alias", answer: func(a *Answer) { a.Members = []int{1, 4} }, wantErr: "member 4 is not a number from the list"},
		{name: "alias zero", answer: func(a *Answer) { a.Members = []int{0, 1} }, wantErr: "member 0"},
		{name: "repeat", answer: func(a *Answer) { a.Members = []int{2, 2} }, wantErr: "member 2 is listed twice"},
		{name: "fewer than two", answer: func(a *Answer) { a.Members = []int{2} }, wantErr: "at least 2"},
		{name: "unknown type", answer: func(a *Answer) { a.Type = "franchise" }, wantErr: `type "franchise"`},
		{name: "blank title", answer: func(a *Answer) { a.Title = "   " }, wantErr: "title must be 1 to 80"},
		{name: "long title", answer: func(a *Answer) { a.Title = strings.Repeat("é", 81) }, wantErr: "title must be 1 to 80"},
		{name: "title of 80", answer: func(a *Answer) { a.Title = strings.Repeat("é", 80) },
			want: Verdict{Keep: true, Items: []string{"c", "a"}, Title: strings.Repeat("é", 80), Type: proposals.TypeSeries, Reason: "Numbered sequels."}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := valid
			a.Members = append([]int(nil), valid.Members...)
			tt.answer(&a)
			got, err := Validate(a, proposals.TypeSeries, items)
			if tt.wantErr != "" {
				if !errors.Is(err, ErrInvalidAnswer) || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want ErrInvalidAnswer with %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Validate = %+v, %v; want %+v", got, err, tt.want)
			}
		})
	}
}

func TestValidateAddition(t *testing.T) {
	items := []Item{{ID: "a"}, {ID: "b"}}
	tests := []struct {
		name    string
		answer  AdditionAnswer
		want    Verdict
		wantErr string
	}{
		{name: "one film is enough", answer: AdditionAnswer{Keep: true, Members: []int{2}, Reason: " The next part. "},
			want: Verdict{Keep: true, Items: []string{"b"}, Type: proposals.TypeSeries, Reason: "The next part."}},
		{name: "none belongs", answer: AdditionAnswer{Reason: "A spin-off."}, want: Verdict{Reason: "A spin-off."}},
		{name: "kept with no films", answer: AdditionAnswer{Keep: true}, wantErr: "at least one member"},
		{name: "unknown alias", answer: AdditionAnswer{Keep: true, Members: []int{3}}, wantErr: "member 3 is not a number from the list"},
		{name: "repeat", answer: AdditionAnswer{Keep: true, Members: []int{1, 1}}, wantErr: "member 1 is listed twice"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ValidateAddition(tt.answer, proposals.TypeSeries, items)
			if tt.wantErr != "" {
				if !errors.Is(err, ErrInvalidAnswer) || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want ErrInvalidAnswer with %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ValidateAddition = %+v, %v; want %+v", got, err, tt.want)
			}
		})
	}
}
