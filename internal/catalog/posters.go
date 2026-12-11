package catalog

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"

	"github.com/SilmarilSoftware/mithrandir/internal/auth/seal"
	"github.com/SilmarilSoftware/mithrandir/internal/connections"
	"github.com/SilmarilSoftware/mithrandir/internal/plex"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// PosterWidths are the widths a poster is served at, in pixels. Posters are
// 2:3, so each is half again as tall.
var PosterWidths = []int{160, 320, 480}

// DefaultPosterCacheBytes bounds the poster cache when no size is set.
const DefaultPosterCacheBytes = 64 << 20

// ErrNoPoster means the item has no poster: Plex has none, or its thumb is
// not a library path.
var ErrNoPoster = errors.New("catalog: no poster")

// Posters fetches item posters from the user's server through Plex's photo
// transcoder, keeping recent ones in a memory cache bounded by size.
type Posters struct {
	Sealer *seal.Sealer
	// NewPMS returns a client for one server endpoint. Outside tests it
	// dials through the SSRF guard.
	NewPMS func(baseURL, token string) (*plex.PMSClient, error)
	// CacheBytes bounds the cache. Zero means DefaultPosterCacheBytes.
	CacheBytes int

	once  sync.Once
	cache *posterCache
}

// Poster returns the poster at thumb on the connection's server, scaled to
// width. The caller has checked the user's access to the connection; the
// cache is per connection, so it never serves one user's server to another.
func (p *Posters) Poster(ctx context.Context, conn store.PlexConnection, thumb string, width int) (plex.Image, error) {
	if !plex.ValidThumb(thumb) {
		return plex.Image{}, ErrNoPoster
	}
	p.once.Do(func() {
		size := p.CacheBytes
		if size <= 0 {
			size = DefaultPosterCacheBytes
		}
		p.cache = newPosterCache(size)
	})
	key := conn.ID + "\x00" + strconv.Itoa(width) + "\x00" + thumb
	if img, ok := p.cache.get(key); ok {
		return img, nil
	}
	token, err := p.Sealer.Open(conn.ServerTokenSealed, connections.ServerTokenAD(conn.ID))
	if err != nil {
		return plex.Image{}, fmt.Errorf("open server token: %w", err)
	}
	pms, err := p.NewPMS(conn.BaseURL, string(token))
	if err != nil {
		return plex.Image{}, fmt.Errorf("plex client: %w", err)
	}
	img, err := pms.Poster(ctx, thumb, width)
	if errors.Is(err, plex.ErrNotFound) {
		return plex.Image{}, ErrNoPoster
	}
	if err != nil {
		return plex.Image{}, err
	}
	p.cache.put(key, img)
	return img, nil
}

// posterCache is a least-recently-used cache bounded by the bytes it holds.
type posterCache struct {
	mu       sync.Mutex
	max, len int
	order    *list.List
	byKey    map[string]*list.Element
}

type posterEntry struct {
	key string
	img plex.Image
}

func newPosterCache(maxBytes int) *posterCache {
	return &posterCache{max: maxBytes, order: list.New(), byKey: map[string]*list.Element{}}
}

func (c *posterCache) get(key string) (plex.Image, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.byKey[key]
	if !ok {
		return plex.Image{}, false
	}
	c.order.MoveToFront(el)
	return el.Value.(*posterEntry).img, true
}

func (c *posterCache) put(key string, img plex.Image) {
	size := len(img.Bytes)
	if size > c.max {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.byKey[key]; ok {
		c.len -= len(el.Value.(*posterEntry).img.Bytes)
		c.order.Remove(el)
		delete(c.byKey, key)
	}
	for c.len+size > c.max {
		last := c.order.Back()
		e := last.Value.(*posterEntry)
		c.order.Remove(last)
		delete(c.byKey, e.key)
		c.len -= len(e.img.Bytes)
	}
	c.byKey[key] = c.order.PushFront(&posterEntry{key: key, img: img})
	c.len += size
}
