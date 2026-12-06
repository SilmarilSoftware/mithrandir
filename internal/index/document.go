// Package index builds the semantic index: one search document per catalog
// item, its content hash, and the fingerprint of the embedding model that
// embedded it. The job that embeds documents and the search over them build
// on these plain functions.
package index

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
)

// leadActors is how many of an item's actors, in billing order, its document
// names.
const leadActors = 5

// Item is what a search document is built from. Nothing in it is specific
// to movies, so later media types use the same document.
type Item struct {
	Title   string
	Year    int
	Summary string
	// Genres and Labels are sets: their order does not change the document.
	Genres, Labels []string
	// Directors and Actors are in billing order; the document names the
	// first few actors only.
	Directors, Actors []string
	Studio            string
}

// Document returns the item's search document: one "Field: value" line per
// field that has a value, in a fixed order, with whitespace collapsed. The
// same item always gives byte-identical output.
func Document(it Item) string {
	var b strings.Builder
	line := func(field, value string) {
		if value == "" {
			return
		}
		b.WriteString(field)
		b.WriteString(": ")
		b.WriteString(value)
		b.WriteByte('\n')
	}
	line("Title", clean(it.Title))
	if it.Year > 0 {
		line("Year", strconv.Itoa(it.Year))
	}
	line("Genres", join(set(it.Genres)))
	line("Directors", join(ordered(it.Directors)))
	actors := ordered(it.Actors)
	line("Cast", join(actors[:min(len(actors), leadActors)]))
	line("Studio", clean(it.Studio))
	line("Labels", join(set(it.Labels)))
	line("Summary", clean(it.Summary))
	return b.String()
}

// ContentHash is the hex SHA-256 of a document. An item whose details
// changed is embedded again only when this changed too.
func ContentHash(doc string) string {
	h := sha256.Sum256([]byte(doc))
	return hex.EncodeToString(h[:])
}

// documentFormat names what Document writes, and is part of every
// fingerprint. A vector is kept for as long as its item's details and the
// fingerprint stay the same (ADR 0037), so a change to Document must change
// this, such as to " doc2": every library is then embedded again, and
// stays searchable by its old vectors until the new index is published.
const documentFormat = ""

// Fingerprint names an embedding model by provider type, model name and
// vector dimensions, and the format of the documents it embeds. Vectors are
// only comparable within one fingerprint, so a new fingerprint means the
// library is embedded again.
func Fingerprint(providerType, model string, dimensions int) string {
	return ContentHash(strconv.Quote(providerType) + " " + strconv.Quote(model) + " " + strconv.Itoa(dimensions) + documentFormat)
}

func clean(s string) string { return strings.Join(strings.Fields(s), " ") }

func join(vs []string) string { return strings.Join(vs, ", ") }

// ordered cleans values and drops empty ones and repeats, keeping order.
func ordered(vs []string) []string {
	out := make([]string, 0, len(vs))
	for _, v := range vs {
		if v = clean(v); v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// set is ordered, sorted.
func set(vs []string) []string {
	out := ordered(vs)
	slices.Sort(out)
	return out
}
