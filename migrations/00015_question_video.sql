-- +goose Up
ALTER TABLE questions
    ADD COLUMN video_key text,
    ADD COLUMN video_content_type text,
    ADD COLUMN video_size_bytes bigint;

ALTER TABLE questions
    ADD CONSTRAINT questions_video_key_check
        CHECK (video_key IS NULL OR char_length(video_key) BETWEEN 1 AND 500),
    ADD CONSTRAINT questions_video_content_type_check
        CHECK (
            video_content_type IS NULL
            OR video_content_type IN ('video/mp4', 'video/webm')
        ),
    ADD CONSTRAINT questions_video_size_check
        CHECK (video_size_bytes IS NULL OR (video_size_bytes > 0 AND video_size_bytes <= 104857600)),
    ADD CONSTRAINT questions_video_pair_check
        CHECK (
            (video_key IS NULL AND video_content_type IS NULL AND video_size_bytes IS NULL)
            OR (video_key IS NOT NULL AND video_content_type IS NOT NULL AND video_size_bytes IS NOT NULL)
        );

-- +goose Down
ALTER TABLE questions
    DROP CONSTRAINT questions_video_pair_check,
    DROP CONSTRAINT questions_video_size_check,
    DROP CONSTRAINT questions_video_content_type_check,
    DROP CONSTRAINT questions_video_key_check;

ALTER TABLE questions
    DROP COLUMN video_size_bytes,
    DROP COLUMN video_content_type,
    DROP COLUMN video_key;
