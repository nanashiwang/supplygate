-- Remove the two offers from each version independently. Do not publish other
-- draft changes, rewrite historical prices, or alter sealed account scopes.
DO $$
DECLARE
    book jsonb;
    section text;
    kept jsonb;
    next_revision bigint;
    changed boolean := false;
BEGIN
    SELECT NULLIF(value, '')::jsonb INTO book
      FROM settings WHERE key = 'supplier_quote_catalog_v1' FOR UPDATE;
    IF book IS NULL THEN
        RETURN;
    END IF;

    next_revision := (book->>'revision')::bigint + 1;
    FOREACH section IN ARRAY ARRAY['draft', 'live'] LOOP
        SELECT COALESCE(jsonb_agg(offer ORDER BY pos), '[]'::jsonb) INTO kept
          FROM jsonb_array_elements(book->section) WITH ORDINALITY AS rows(offer, pos)
         WHERE (offer->>'platform' IN ('gemini', 'antigravity')
            AND lower(btrim(offer->>'model')) IN ('gemini-4', 'gemini-4-argon', 'models/gemini-4', 'models/gemini-4-argon')) IS NOT TRUE;
        IF kept <> book->section THEN
            changed := true;
            book := jsonb_set(book, ARRAY[section], kept);
            IF section = 'live' THEN
                book := book || jsonb_build_object('published_revision', next_revision, 'published_at', clock_timestamp());
            END IF;
        END IF;
    END LOOP;

    IF changed THEN
        UPDATE settings
           SET value = jsonb_set(book, '{revision}', to_jsonb(next_revision))::text,
               updated_at = GREATEST(clock_timestamp(), updated_at + INTERVAL '1 microsecond')
         WHERE key = 'supplier_quote_catalog_v1';
    END IF;
END $$;
