CREATE TABLE users(
    user_id BIGINT GENERATED ALWAYS AS IDENTITY,
    email TEXT UNIQUE NOT NULL CHECK (email = lower(email)),
    holder_name TEXT NOT NULL,
    PRIMARY KEY(user_id)
);