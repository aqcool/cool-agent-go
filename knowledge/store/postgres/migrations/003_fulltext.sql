-- Keep adjacent Han pairs and whole alphanumeric words. Punctuation breaks pairs.
CREATE FUNCTION knowledge_search_terms(input text, separator text) RETURNS text
LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE AS $$
    SELECT string_agg(coalesce(han || next_han, word), separator ORDER BY pos)
    FROM (
        SELECT pos, token[1] AS han, token[2] AS word,
               lead(token[1]) OVER (ORDER BY pos) AS next_han
        FROM regexp_matches(input COLLATE "C", '([㐀-䶿一-鿿𠀀-𲎯])|([A-Za-z0-9]+)|.', 'g')
             WITH ORDINALITY AS parts(token, pos)
    ) AS terms
$$;

ALTER TABLE knowledge_chunk ADD COLUMN search_vector tsvector
    GENERATED ALWAYS AS (to_tsvector('simple', knowledge_search_terms(content, ' '))) STORED;
CREATE INDEX knowledge_chunk_fulltext ON knowledge_chunk USING gin (search_vector);
