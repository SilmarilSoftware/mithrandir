// Package media lists the kinds of Plex library Mithrandir organises,
// movies and TV shows, and everything about a kind that code outside the
// Plex client would otherwise branch on: what prompts and pages call its
// items, and what Plex's fields mean for them. Code asks Of for a library's
// kind rather than comparing media type strings, so a new kind is one more
// entry in Kinds.
package media

import "fmt"

// Kind is one kind of library.
type Kind struct {
	// Type is Plex's section type, as stored on libraries and their items.
	Type string
	// Library is what prompts call such a library.
	Library string
	// One and Many name one item and several, as people say them.
	One, Many string
	// Studio is what Plex's studio field holds for these items.
	Studio string
	// Sequel is an item that plainly continues others, for prompts.
	Sequel string
	// Notes are what a chat model must know about these items that their
	// words do not say, as sentences. Movies need none.
	Notes string
}

// The kinds. Movie is also the kind of a library with no media type, as
// every library was before TV.
var (
	Movie = Kind{
		Type: "movie", Library: "movie library", One: "movie", Many: "movies", Studio: "studio",
		Sequel: "the next movie of a series",
	}
	Show = Kind{
		Type: "show", Library: "TV library", One: "show", Many: "shows", Studio: "network",
		Sequel: "a spin-off of a show",
		Notes: "Every item in it is a TV show, never an episode. A show's runtime is one episode's, its studio is its network, " +
			"and a playlist of a show plays all of its episodes.",
	}
)

// Kinds are every kind Mithrandir reads, in the order pages list them.
var Kinds = []Kind{Movie, Show}

// Of returns the kind of a library or item of the media type. Any type
// that is not one of Kinds gets Movie.
func Of(mediaType string) Kind {
	for _, k := range Kinds {
		if k.Type == mediaType {
			return k
		}
	}
	return Movie
}

// Supported reports whether a Plex section of the type is one Mithrandir
// reads.
func Supported(sectionType string) bool {
	for _, k := range Kinds {
		if k.Type == sectionType {
			return true
		}
	}
	return false
}

// Count names n items: "1 movie", "12 shows".
func (k Kind) Count(n int) string {
	if n == 1 {
		return "1 " + k.One
	}
	return fmt.Sprintf("%d %s", n, k.Many)
}
