package fakeplex

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"slices"
	"strconv"
)

// AddMovie adds m to a section with the next free rating key, as a scan
// that found a new film would, and returns the key.
func (f *Fake) AddMovie(sectionKey string, m Movie) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.secMu.Lock()
	defer f.secMu.Unlock()
	i := slices.IndexFunc(f.fx.Sections, func(s Section) bool { return s.Key == sectionKey })
	if i < 0 {
		return "", fmt.Errorf("fakeplex: no section %s", sectionKey)
	}
	m.RatingKey = strconv.Itoa(f.nextKey)
	f.nextKey++
	s := &f.fx.Sections[i]
	s.Movies = append(slices.Clip(s.Movies), m)
	f.keys = nil
	return m.RatingKey, nil
}

// SendWebhook posts event to url as Plex posts a webhook: multipart form
// data with the event as JSON in a payload field and a poster in a thumb
// field. The event names the fake's server and the section, with the
// section's last movie as its metadata.
func (f *Fake) SendWebhook(ctx context.Context, client *http.Client, url, event, sectionKey string) (*http.Response, error) {
	meta := map[string]any{"type": "movie", "librarySectionType": "movie"}
	if s, ok := f.section(sectionKey); ok {
		meta["librarySectionID"] = mustAtoi(s.Key)
		meta["librarySectionTitle"] = s.Title
		if n := len(s.Movies); n > 0 {
			meta["ratingKey"], meta["title"] = s.Movies[n-1].RatingKey, s.Movies[n-1].Title
		}
	}
	payload, err := json.Marshal(map[string]any{
		"event": event, "user": true, "owner": true,
		"Account":  map[string]any{"id": f.fx.User.ID, "title": f.fx.User.Title},
		"Server":   map[string]any{"title": f.fx.Server.Name, "uuid": f.fx.Server.MachineIdentifier},
		"Metadata": meta,
	})
	if err != nil {
		return nil, err
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	if err := mw.WriteField("payload", string(payload)); err != nil {
		return nil, err
	}
	thumb, err := mw.CreateFormFile("thumb", "thumb.jpg")
	if err != nil {
		return nil, err
	}
	if _, err := thumb.Write(bytes.Repeat([]byte{0xff}, 2048)); err != nil {
		return nil, err
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("User-Agent", "PlexMediaServer/"+f.fx.Server.Version)
	return client.Do(req)
}
