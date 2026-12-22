-- 0001_create_additions.sql
-- The one table this service writes. numeric(30,10) holds the inputs and the
-- sum exactly as Postgres computes them, so a caller can read the row back and
-- get the same number the API returned.

CREATE TABLE IF NOT EXISTS additions (
    id         bigserial      PRIMARY KEY,
    a          numeric(30,10) NOT NULL,
    b          numeric(30,10) NOT NULL,
    result     numeric(30,10) NOT NULL,
    created_at timestamptz    NOT NULL DEFAULT now()
);

COMMENT ON TABLE additions IS 'Every addition the go-add API has served.';
