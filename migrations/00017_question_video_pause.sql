-- +goose Up
ALTER TABLE questions
    ADD COLUMN video_pause_at_sec integer;

ALTER TABLE questions
    ADD CONSTRAINT questions_video_pause_at_sec_check
        CHECK (video_pause_at_sec IS NULL OR video_pause_at_sec BETWEEN 1 AND 86400);

-- +goose Down
ALTER TABLE questions
    DROP CONSTRAINT questions_video_pause_at_sec_check;

ALTER TABLE questions
    DROP COLUMN video_pause_at_sec;
