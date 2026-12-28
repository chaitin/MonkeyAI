-- 空资源 ID 表示本轮完整采集了该类型，可与同类型的用量明细并存。
CREATE TABLE IF NOT EXISTS session_resource_usages (
    session_id uuid NOT NULL,
    turn_index integer NOT NULL,
    kind text NOT NULL,
    resource_id uuid,
    use_count integer NOT NULL,
    UNIQUE NULLS NOT DISTINCT (session_id, turn_index, kind, resource_id),
    FOREIGN KEY (session_id, turn_index) REFERENCES session_turns_keys(session_id, turn_index) ON DELETE CASCADE
);
