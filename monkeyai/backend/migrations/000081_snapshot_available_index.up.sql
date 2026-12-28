CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_session_snapshot_items_available
    ON session_resource_snapshot_items (kind, session_id, snapshot_id) INCLUDE (resource_id)
    WHERE enabled AND available;
