package candidates

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
)

// MaxTitle is the longest title, in characters, an answer may give.
const MaxTitle = 80

// Answer is the model's verdict on one group, in the schema it is asked
// for. Members are aliases from the prompt: card numbers, from 1.
type Answer struct {
	Keep    bool   `json:"keep"`
	Members []int  `json:"members"`
	Title   string `json:"title"`
	Type    string `json:"type"`
	Reason  string `json:"reason"`
}

// Verdict is a valid answer with its aliases mapped back to item IDs. Type
// is the group's type, not the answer's.
type Verdict struct {
	Keep   bool
	Items  []string
	Title  string
	Type   proposals.Type
	Reason string
}

// franchise are the types that say the same thing about a group of sequels.
var franchise = map[proposals.Type]bool{proposals.TypeSeries: true, proposals.TypeUniverse: true}

// sameKind reports whether two types say the same thing about a group.
func sameKind(a, b proposals.Type) bool { return a == b || (franchise[a] && franchise[b]) }

// ErrInvalidAnswer wraps every reason an answer is refused.
var ErrInvalidAnswer = errors.New("invalid answer")

// Validate checks an answer about a group of the given type for the items
// the prompt showed, where alias i is items[i-1]. An answer that drops the
// group needs nothing else. One that keeps it may only name aliases from the
// prompt, each once, and must keep at least MinItems, give a known type and
// a title of 1 to MaxTitle characters.
//
// A group's type comes from its source, so the answer's type is not stored.
// It is a check: an answer that keeps a director's group as a series has
// found another collection inside the group, most often a piece of one the
// library already has. That answer is valid and counts as a drop.
func Validate(a Answer, typ proposals.Type, items []Item) (Verdict, error) {
	v := Verdict{Keep: a.Keep, Reason: strings.TrimSpace(a.Reason)}
	if !a.Keep {
		return v, nil
	}
	seen := make(map[int]bool, len(a.Members))
	for _, m := range a.Members {
		switch {
		case m < 1 || m > len(items):
			return Verdict{}, fmt.Errorf("%w: member %d is not a number from the list (1 to %d)", ErrInvalidAnswer, m, len(items))
		case seen[m]:
			return Verdict{}, fmt.Errorf("%w: member %d is listed twice", ErrInvalidAnswer, m)
		}
		seen[m] = true
		v.Items = append(v.Items, items[m-1].ID)
	}
	if len(v.Items) < MinItems {
		return Verdict{}, fmt.Errorf("%w: keep at least %d members, or set keep to false", ErrInvalidAnswer, MinItems)
	}
	answered := proposals.Type(a.Type)
	if !slices.Contains(proposals.Types, answered) {
		return Verdict{}, fmt.Errorf("%w: type %q is not one of the listed types", ErrInvalidAnswer, a.Type)
	}
	if !sameKind(answered, typ) {
		reason := fmt.Sprintf("Kept as a %s collection, which is not the %s it was asked about. %s", answered, typ, v.Reason)
		return Verdict{Reason: strings.TrimSpace(reason)}, nil
	}
	v.Type = typ
	v.Title = strings.TrimSpace(a.Title)
	if n := utf8.RuneCountInString(v.Title); n < 1 || n > MaxTitle {
		return Verdict{}, fmt.Errorf("%w: the title must be 1 to %d characters", ErrInvalidAnswer, MaxTitle)
	}
	return v, nil
}
