-- +goose Up
CREATE TABLE endpoints (
    id          uuid PRIMARY KEY DEFAULT uuidv7(),
    consumer_id uuid NOT NULL REFERENCES consumers (id) ON DELETE CASCADE,
    url         text NOT NULL,
    description text NOT NULL DEFAULT '',
    event_types text[] NOT NULL DEFAULT '{}',
    state       text NOT NULL DEFAULT 'active' CHECK (state IN ('active', 'disabled')),
    secret      text NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX endpoints_consumer_id_id ON endpoints (consumer_id, id DESC);

-- +goose Down
DROP TABLE endpoints;
