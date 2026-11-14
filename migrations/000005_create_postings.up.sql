CREATE TABLE postings(
    p_id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    journal_id BIGINT REFERENCES journal_entries(j_ID) NOT NULL,
    acc_no BIGINT REFERENCES accounts(acc_no) NOT NULL,
    amount BIGINT NOT NULL,
    CHECK (amount <> 0)
);