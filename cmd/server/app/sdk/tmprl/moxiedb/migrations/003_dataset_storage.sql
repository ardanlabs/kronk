ALTER TABLE datasets
    ADD COLUMN instructions text CHECK (
        instructions IS NULL OR char_length(instructions) BETWEEN 1 AND 2000
    ),
    ADD COLUMN storage_directory text UNIQUE CHECK (
        storage_directory IS NULL OR (
            storage_directory <> ''
            AND storage_directory !~ '(^/|(^|/)\.\.?(/|$)|\\|^[A-Za-z]:)'
            AND storage_directory !~ '//|/$'
        )
    );
