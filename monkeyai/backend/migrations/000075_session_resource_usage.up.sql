CREATE TABLE session_resource_usage (
    session_id uuid NOT NULL,
    turn_index integer NOT NULL,
    kind text NOT NULL CHECK (kind IN ('knowledge_base', 'rule')),
    resource_id uuid NOT NULL,
    use_count integer NOT NULL CHECK (use_count BETWEEN 1 AND 10000 AND (kind <> 'rule' OR use_count = 1)),
    PRIMARY KEY (session_id, turn_index, kind, resource_id),
    FOREIGN KEY (session_id, turn_index) REFERENCES session_turns_keys(session_id, turn_index) ON DELETE CASCADE
);

CREATE TABLE session_usage_coverage (
    session_id uuid NOT NULL,
    turn_index integer NOT NULL,
    kind text NOT NULL CHECK (kind IN ('knowledge_base', 'rule')),
    PRIMARY KEY (session_id, turn_index, kind),
    FOREIGN KEY (session_id, turn_index) REFERENCES session_turns_keys(session_id, turn_index) ON DELETE CASCADE
);
