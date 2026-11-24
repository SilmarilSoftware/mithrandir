-- Proposals: what auto-categorization and chat suggest, and what applying
-- them produced in Plex. A run belongs to one library and records its source;
-- each proposal in it has a type, a target (collection or playlist) and a
-- lifecycle state; its items are library items of the run's library.
--
-- proposal_apply_results keeps the durable remote result of an apply, so
-- finishing an apply never creates a second collection or playlist.
-- managed_outputs are the collections and playlists Mithrandir created and
-- keeps in sync. Every row carries user_id, and children point at their
-- parent through the composite (id, user_id) key.

-- +goose Up
CREATE TABLE proposal_runs (
    id TEXT PRIMARY KEY CHECK (id <> ''),
    user_id TEXT NOT NULL,
    library_id TEXT NOT NULL,
    source TEXT NOT NULL CHECK (source IN ('auto', 'chat')),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE (id, user_id),
    FOREIGN KEY (library_id, user_id) REFERENCES libraries (id, user_id) ON DELETE CASCADE
) STRICT;
CREATE INDEX idx_proposal_runs_library ON proposal_runs (library_id, created_at);
CREATE INDEX idx_proposal_runs_user ON proposal_runs (user_id);

CREATE TABLE proposals (
    id TEXT PRIMARY KEY CHECK (id <> ''),
    user_id TEXT NOT NULL,
    run_id TEXT NOT NULL,
    type TEXT NOT NULL CHECK (type IN (
        'series', 'universe', 'actor', 'director', 'genre', 'decade', 'year', 'studio', 'label', 'plex_collection'
    )),
    title TEXT NOT NULL CHECK (title <> ''),
    explanation TEXT NOT NULL DEFAULT '',
    target TEXT NOT NULL CHECK (target IN ('collection', 'playlist')),
    state TEXT NOT NULL CHECK (state IN (
        'staged', 'approved', 'rejected', 'applying', 'apply_pending', 'applied', 'apply_uncertain'
    )),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE (id, user_id),
    FOREIGN KEY (run_id, user_id) REFERENCES proposal_runs (id, user_id) ON DELETE CASCADE
) STRICT;
CREATE INDEX idx_proposals_run ON proposals (run_id);
CREATE INDEX idx_proposals_user_state ON proposals (user_id, state);

CREATE TABLE proposal_items (
    proposal_id TEXT NOT NULL,
    item_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    position INTEGER NOT NULL,
    PRIMARY KEY (proposal_id, item_id),
    FOREIGN KEY (proposal_id, user_id) REFERENCES proposals (id, user_id) ON DELETE CASCADE,
    FOREIGN KEY (item_id, user_id) REFERENCES library_items (id, user_id) ON DELETE CASCADE
) STRICT;
CREATE INDEX idx_proposal_items_item ON proposal_items (item_id);

CREATE TABLE proposal_apply_results (
    proposal_id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL,
    rating_key TEXT NOT NULL CHECK (rating_key <> ''),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    FOREIGN KEY (proposal_id, user_id) REFERENCES proposals (id, user_id) ON DELETE CASCADE
) STRICT;

-- last_proposal_id has no ON DELETE action: SET NULL would also null
-- user_id. A proposal an output still points at cannot be deleted on its own.
CREATE TABLE managed_outputs (
    id TEXT PRIMARY KEY CHECK (id <> ''),
    user_id TEXT NOT NULL,
    library_id TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('collection', 'playlist')),
    rating_key TEXT NOT NULL CHECK (rating_key <> ''),
    title TEXT NOT NULL DEFAULT '',
    last_proposal_id TEXT,
    last_synced_at INTEGER,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE (id, user_id),
    UNIQUE (library_id, kind, rating_key),
    FOREIGN KEY (library_id, user_id) REFERENCES libraries (id, user_id) ON DELETE CASCADE,
    FOREIGN KEY (last_proposal_id, user_id) REFERENCES proposals (id, user_id)
) STRICT;
CREATE INDEX idx_managed_outputs_user ON managed_outputs (user_id);
CREATE INDEX idx_managed_outputs_last_proposal ON managed_outputs (last_proposal_id);

-- +goose Down
DROP TABLE managed_outputs;
DROP TABLE proposal_apply_results;
DROP TABLE proposal_items;
DROP TABLE proposals;
DROP TABLE proposal_runs;
