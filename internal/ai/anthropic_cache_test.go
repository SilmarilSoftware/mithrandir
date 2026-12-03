package ai

import (
	"encoding/json"
	"testing"
)

func TestMarkCacheBreakpoints(t *testing.T) {
	const mark = `{"type":"ephemeral"}`
	tests := []struct {
		name string
		body string
		// top is the top-level cache_control wanted, or "" for none.
		top string
		// system and tools are the cache_control wanted on each one's last
		// block, or "" for none.
		system, tools string
	}{
		{
			name:   "a tool loop caches the conversation and the system prompt",
			body:   `{"system":[{"type":"text","text":"s"}],"tools":[{"name":"a"},{"name":"b"}],"messages":[]}`,
			top:    mark,
			system: mark,
		},
		{
			name:  "tools without a system prompt mark the last tool",
			body:  `{"tools":[{"name":"a"},{"name":"b"}],"messages":[]}`,
			top:   mark,
			tools: mark,
		},
		{
			name:   "a single call caches only its system prompt",
			body:   `{"system":[{"type":"text","text":"s"}],"messages":[]}`,
			system: mark,
		},
		{
			name:   "an empty tool list is no tool loop",
			body:   `{"system":[{"type":"text","text":"s"}],"tools":[],"messages":[]}`,
			system: mark,
		},
		{
			name: "a call with neither is left uncached",
			body: `{"messages":[]}`,
		},
		{
			name:   "a cache_control already set is kept",
			body:   `{"cache_control":{"type":"ephemeral","ttl":"1h"},"system":[{"type":"text","text":"s"}],"messages":[]}`,
			top:    `{"type":"ephemeral","ttl":"1h"}`,
			system: mark,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := markCacheBreakpoints([]byte(tt.body))
			if err != nil {
				t.Fatalf("markCacheBreakpoints: %v", err)
			}
			var req struct {
				CacheControl json.RawMessage              `json:"cache_control"`
				System       []map[string]json.RawMessage `json:"system"`
				Tools        []map[string]json.RawMessage `json:"tools"`
			}
			if err := json.Unmarshal(out, &req); err != nil {
				t.Fatalf("decode %s: %v", out, err)
			}
			if got := string(req.CacheControl); got != tt.top {
				t.Errorf("top-level cache_control = %q, want %q", got, tt.top)
			}
			for _, c := range []struct {
				key    string
				blocks []map[string]json.RawMessage
				want   string
			}{{"system", req.System, tt.system}, {"tools", req.Tools, tt.tools}} {
				got := ""
				if n := len(c.blocks); n > 0 {
					got = string(c.blocks[n-1]["cache_control"])
				}
				if got != c.want {
					t.Errorf("last %s block cache_control = %q, want %q", c.key, got, c.want)
				}
			}
		})
	}
}

func TestMarkCacheBreakpointsRefusesABodyItCannotParse(t *testing.T) {
	if _, err := markCacheBreakpoints([]byte("not json")); err == nil {
		t.Error("markCacheBreakpoints(not json) = nil error, want one so the body goes out unchanged")
	}
}
