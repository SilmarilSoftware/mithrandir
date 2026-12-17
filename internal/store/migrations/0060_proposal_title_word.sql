-- Titles a model gives lose a last word "Collection" or "Playlist", which
-- Plex already shows (proposals.CleanTitle). This applies the rule to the
-- proposals already waiting for review, staged or approved:
-- "Evangelion Collection" becomes "Evangelion".
--
-- A title keeps the word when a studio or label of one of its items has it
-- ("The Criterion Collection"), or when only an article or a possessive
-- would be left ("My Collection"). An addition's title names a collection
-- Plex already has, so it stays.
--
-- The old titles are not kept, so Down changes nothing.

-- +goose Up
UPDATE proposals
SET title = rtrim(substr(title, 1, length(title) - length('collection')), ' -:,|–—·')
WHERE state IN ('staged', 'approved') AND output_id IS NULL
    AND lower(title) LIKE '% collection'
    AND lower(trim(rtrim(substr(title, 1, length(title) - length('collection')), ' -:,|–—·'))) NOT IN (
        '', 'a', 'an', 'the', 'my', 'our', 'your', 'their', 'his', 'her', 'this'
    )
    AND NOT EXISTS (
        SELECT 1
        FROM proposal_items pi
        JOIN library_items i ON i.id = pi.item_id AND i.user_id = pi.user_id
        JOIN item_facets f ON f.details_id = i.details_id
        WHERE pi.proposal_id = proposals.id AND f.kind IN ('studio', 'label')
            AND (' ' || lower(f.value) || ' ') LIKE '% collection %'
    );

UPDATE proposals
SET title = rtrim(substr(title, 1, length(title) - length('playlist')), ' -:,|–—·')
WHERE state IN ('staged', 'approved') AND output_id IS NULL
    AND lower(title) LIKE '% playlist'
    AND lower(trim(rtrim(substr(title, 1, length(title) - length('playlist')), ' -:,|–—·'))) NOT IN (
        '', 'a', 'an', 'the', 'my', 'our', 'your', 'their', 'his', 'her', 'this'
    )
    AND NOT EXISTS (
        SELECT 1
        FROM proposal_items pi
        JOIN library_items i ON i.id = pi.item_id AND i.user_id = pi.user_id
        JOIN item_facets f ON f.details_id = i.details_id
        WHERE pi.proposal_id = proposals.id AND f.kind IN ('studio', 'label')
            AND (' ' || lower(f.value) || ' ') LIKE '% playlist %'
    );

-- +goose Down
-- Nothing to undo.
