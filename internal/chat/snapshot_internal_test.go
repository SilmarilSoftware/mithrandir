package chat

import (
	"encoding/json"
	"testing"
)

func TestCompactKeepsTextThatIsNotJSON(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]string{`{ "a": [1, 2] }`: `{"a":[1,2]}`, `not json`: `not json`} {
		if got := compact(json.RawMessage(raw)); got != want {
			t.Errorf("compact(%q) = %q, want %q", raw, got, want)
		}
	}
}
