CREATE TABLE journal_entries(
    j_ID BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    type_of_transaction TEXT NOT NULL,
    CHECK(
        type_of_transaction='deposit'
        OR
        type_of_transaction='transfer'
        OR
        type_of_transaction='refund'
        OR
        type_of_transaction='withdraw'
        OR
        type_of_transaction='conversion'
    )
);