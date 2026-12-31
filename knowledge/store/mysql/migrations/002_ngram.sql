CREATE FULLTEXT INDEX knowledge_chunk_content_ngram
    ON knowledge_chunk (content) WITH PARSER ngram;
