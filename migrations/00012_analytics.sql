-- +goose Up
CREATE TABLE analytics_events (
    id uuid PRIMARY KEY,
    event_name text NOT NULL,
    occurred_at timestamptz NOT NULL DEFAULT now(),
    received_at timestamptz NOT NULL DEFAULT now(),
    anonymous_id uuid,
    visit_id uuid,
    user_id uuid REFERENCES users (id) ON DELETE SET NULL,
    quiz_id uuid REFERENCES quizzes (id) ON DELETE SET NULL,
    game_session_id uuid REFERENCES game_sessions (id) ON DELETE SET NULL,
    properties jsonb NOT NULL DEFAULT '{}'::jsonb,
    CONSTRAINT analytics_events_name_check CHECK (event_name IN (
        'landing_view',
        'signup_cta_clicked',
        'user_registered',
        'email_verified',
        'quiz_created',
        'quiz_ready',
        'game_session_created',
        'player_joined',
        'game_started',
        'game_finished'
    ))
);

CREATE INDEX analytics_events_name_time_idx ON analytics_events (event_name, occurred_at);
CREATE INDEX analytics_events_visit_time_idx ON analytics_events (visit_id, occurred_at) WHERE visit_id IS NOT NULL;
CREATE INDEX analytics_events_user_time_idx ON analytics_events (user_id, occurred_at) WHERE user_id IS NOT NULL;
CREATE INDEX analytics_events_quiz_idx ON analytics_events (quiz_id) WHERE quiz_id IS NOT NULL;
CREATE INDEX analytics_events_session_idx ON analytics_events (game_session_id) WHERE game_session_id IS NOT NULL;

CREATE UNIQUE INDEX analytics_events_user_registered_uq
    ON analytics_events (user_id) WHERE event_name = 'user_registered';
CREATE UNIQUE INDEX analytics_events_email_verified_uq
    ON analytics_events (user_id) WHERE event_name = 'email_verified';
CREATE UNIQUE INDEX analytics_events_quiz_created_uq
    ON analytics_events (quiz_id) WHERE event_name = 'quiz_created';
CREATE UNIQUE INDEX analytics_events_quiz_ready_uq
    ON analytics_events (quiz_id) WHERE event_name = 'quiz_ready';
CREATE UNIQUE INDEX analytics_events_session_created_uq
    ON analytics_events (game_session_id) WHERE event_name = 'game_session_created';
CREATE UNIQUE INDEX analytics_events_session_started_uq
    ON analytics_events (game_session_id) WHERE event_name = 'game_started';
CREATE UNIQUE INDEX analytics_events_session_finished_uq
    ON analytics_events (game_session_id) WHERE event_name = 'game_finished';
CREATE UNIQUE INDEX analytics_events_player_joined_uq
    ON analytics_events (game_session_id, (properties ->> 'player_id')) WHERE event_name = 'player_joined';

CREATE TABLE user_attributions (
    user_id uuid PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    anonymous_id uuid,
    visit_id uuid,
    first_visit_at timestamptz NOT NULL,
    registered_at timestamptz NOT NULL,
    utm_source text NOT NULL DEFAULT '',
    utm_medium text NOT NULL DEFAULT '',
    utm_campaign text NOT NULL DEFAULT '',
    utm_term text NOT NULL DEFAULT '',
    utm_content text NOT NULL DEFAULT '',
    external_click_id text NOT NULL DEFAULT '',
    referrer text NOT NULL DEFAULT '',
    landing_page text NOT NULL DEFAULT ''
);

CREATE INDEX user_attributions_visit_idx ON user_attributions (visit_id) WHERE visit_id IS NOT NULL;
CREATE INDEX user_attributions_source_idx ON user_attributions (utm_source, utm_medium, utm_campaign);

CREATE VIEW funnel_daily AS
WITH visits AS (
    SELECT DISTINCT ON (visit_id)
        visit_id,
        date_trunc('day', occurred_at)::date AS cohort_date,
        COALESCE(NULLIF(properties ->> 'utm_source', ''), 'direct') AS utm_source,
        COALESCE(properties ->> 'utm_medium', '') AS utm_medium,
        COALESCE(properties ->> 'utm_campaign', '') AS utm_campaign
    FROM analytics_events
    WHERE event_name = 'landing_view' AND visit_id IS NOT NULL
    ORDER BY visit_id, occurred_at
),
first_events AS (
    SELECT
        user_id,
        MIN(occurred_at) FILTER (WHERE event_name = 'email_verified') AS email_verified_at,
        MIN(occurred_at) FILTER (WHERE event_name = 'quiz_created') AS quiz_created_at,
        MIN(occurred_at) FILTER (WHERE event_name = 'quiz_ready') AS quiz_ready_at,
        MIN(occurred_at) FILTER (WHERE event_name = 'game_session_created') AS game_session_created_at,
        MIN(occurred_at) FILTER (WHERE event_name = 'game_started') AS game_started_at,
        MIN(occurred_at) FILTER (WHERE event_name = 'game_finished') AS game_finished_at
    FROM analytics_events
    WHERE user_id IS NOT NULL
    GROUP BY user_id
)
SELECT
    v.cohort_date,
    v.utm_source,
    v.utm_medium,
    v.utm_campaign,
    COUNT(DISTINCT v.visit_id) AS visits,
    COUNT(DISTINCT ua.user_id) AS registrations,
    COUNT(DISTINCT ua.user_id) FILTER (WHERE fe.email_verified_at IS NOT NULL) AS verified_users,
    COUNT(DISTINCT ua.user_id) FILTER (WHERE fe.quiz_created_at IS NOT NULL) AS quiz_creators,
    COUNT(DISTINCT ua.user_id) FILTER (WHERE fe.quiz_ready_at IS NOT NULL) AS quiz_ready_users,
    COUNT(DISTINCT ua.user_id) FILTER (WHERE fe.game_session_created_at IS NOT NULL) AS session_creators,
    COUNT(DISTINCT ua.user_id) FILTER (WHERE fe.game_started_at IS NOT NULL) AS game_starters,
    COUNT(DISTINCT ua.user_id) FILTER (WHERE fe.game_finished_at IS NOT NULL) AS game_finishers,
    COUNT(DISTINCT ua.user_id) FILTER (
        WHERE fe.game_started_at IS NOT NULL
          AND fe.game_started_at <= ua.registered_at + interval '7 days'
    ) AS activated_7d,
    ROUND(100 * COUNT(DISTINCT ua.user_id)::numeric / NULLIF(COUNT(DISTINCT v.visit_id), 0), 2) AS visit_to_registration,
    ROUND(100 * (COUNT(DISTINCT ua.user_id) FILTER (WHERE fe.quiz_created_at IS NOT NULL))::numeric
        / NULLIF(COUNT(DISTINCT ua.user_id), 0), 2) AS registration_to_quiz,
    ROUND(100 * (COUNT(DISTINCT ua.user_id) FILTER (WHERE fe.game_started_at IS NOT NULL))::numeric
        / NULLIF(COUNT(DISTINCT ua.user_id) FILTER (WHERE fe.quiz_created_at IS NOT NULL), 0), 2) AS quiz_to_game,
    ROUND(100 * (COUNT(DISTINCT ua.user_id) FILTER (WHERE fe.game_started_at IS NOT NULL))::numeric
        / NULLIF(COUNT(DISTINCT v.visit_id), 0), 2) AS visit_to_game,
    ROUND(100 * (COUNT(DISTINCT ua.user_id) FILTER (
        WHERE fe.game_started_at IS NOT NULL
          AND fe.game_started_at <= ua.registered_at + interval '7 days'
    ))::numeric / NULLIF(COUNT(DISTINCT ua.user_id), 0), 2) AS registration_to_activation_7d,
    percentile_cont(0.5) WITHIN GROUP (
        ORDER BY extract(epoch FROM fe.game_started_at - ua.registered_at)
    ) FILTER (WHERE fe.game_started_at IS NOT NULL) AS median_time_to_first_game_seconds
FROM visits v
LEFT JOIN user_attributions ua ON ua.visit_id = v.visit_id
LEFT JOIN first_events fe ON fe.user_id = ua.user_id
GROUP BY v.cohort_date, v.utm_source, v.utm_medium, v.utm_campaign;

-- +goose Down
DROP VIEW funnel_daily;
DROP TABLE user_attributions;
DROP TABLE analytics_events;
