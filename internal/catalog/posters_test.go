package catalog

import (
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/plex"
)

func TestPosterCacheEvictsLeastRecentlyUsed(t *testing.T) {
	t.Parallel()
	img := func(n int) plex.Image { return plex.Image{Bytes: make([]byte, n), ContentType: "image/png"} }
	c := newPosterCache(10)
	c.put("a", img(4))
	c.put("b", img(4))
	if _, ok := c.get("a"); !ok { // a is now the most recently used
		t.Fatal("a missing")
	}
	c.put("c", img(4)) // over the bound: b goes
	if _, ok := c.get("b"); ok {
		t.Error("b kept, want it evicted")
	}
	for _, k := range []string{"a", "c"} {
		if _, ok := c.get(k); !ok {
			t.Errorf("%s evicted, want it kept", k)
		}
	}
	c.put("huge", img(11)) // larger than the whole cache: not kept
	if _, ok := c.get("huge"); ok || c.len != 8 {
		t.Errorf("huge kept or size %d changed, want it skipped and size 8", c.len)
	}
	c.put("a", img(6)) // replacing an entry counts its new size only
	if c.len != 10 {
		t.Errorf("size after replacing a = %d, want 10", c.len)
	}
}
