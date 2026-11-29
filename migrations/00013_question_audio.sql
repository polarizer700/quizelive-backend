-- +goose Up
ALTER TABLE questions
    ADD COLUMN audio_key text,
    ADD COLUMN audio_content_type text,
    ADD COLUMN audio_size_bytes bigint;

ALTER TABLE questions
    ADD CONSTRAINT questions_audio_key_check
        CHECK (audio_key IS NULL OR char_length(audio_key) BETWEEN 1 AND 500),
    ADD CONSTRAINT questions_audio_content_type_check
        CHECK (
            audio_content_type IS NULL
            OR audio_content_type IN ('audio/mpeg', 'audio/mp4', 'audio/ogg', 'audio/wav')
        ),
    ADD CONSTRAINT questions_audio_size_check
        CHECK (audio_size_bytes IS NULL OR (audio_size_bytes > 0 AND audio_size_bytes <= 20971520)),
    ADD CONSTRAINT questions_audio_pair_check
        CHECK (
            (audio_key IS NULL AND audio_content_type IS NULL AND audio_size_bytes IS NULL)
            OR (audio_key IS NOT NULL AND audio_content_type IS NOT NULL AND audio_size_bytes IS NOT NULL)
        );

-- +goose Down
ALTER TABLE questions
    DROP CONSTRAINT questions_audio_pair_check,
    DROP CONSTRAINT questions_audio_size_check,
    DROP CONSTRAINT questions_audio_content_type_check,
    DROP CONSTRAINT questions_audio_key_check;

ALTER TABLE questions
    DROP COLUMN audio_size_bytes,
    DROP COLUMN audio_content_type,
    DROP COLUMN audio_key;
