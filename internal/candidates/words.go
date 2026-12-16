package candidates

// Words are what prompts call a library and its items: movies in a movie
// library, shows in a show library.
type Words struct {
	// Library names the library, such as "movie library". One and Many
	// name one item and several. Studio is what Plex's studio field is to
	// them: a film's studio, a show's network.
	Library, One, Many, Studio string
}

// WordsFor returns the words for a library of the media type. Any type but
// "show" gets the movie words.
func WordsFor(mediaType string) Words {
	if mediaType == "show" {
		return Words{Library: "TV library", One: "show", Many: "shows", Studio: "network"}
	}
	return Words{Library: "movie library", One: "movie", Many: "movies", Studio: "studio"}
}
