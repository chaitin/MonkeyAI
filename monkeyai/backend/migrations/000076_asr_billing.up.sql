DO $$
DECLARE rel regclass; child regclass;
BEGIN
 FOR rel IN
  SELECT source_relation FROM billing_activity_partition_state WHERE table_name='billing_transactions'
  UNION SELECT target_relation FROM billing_activity_partition_state WHERE table_name='billing_transactions'
 LOOP
  EXECUTE format('ALTER TABLE %s DROP CONSTRAINT IF EXISTS billing_transactions_category_check',rel);
  FOR child IN SELECT relid FROM pg_partition_tree(rel) WHERE level>0 ORDER BY level LOOP
   EXECUTE format('ALTER TABLE %s DROP CONSTRAINT IF EXISTS billing_transactions_category_check',child);
  END LOOP;
  EXECUTE format('ALTER TABLE %s ADD CONSTRAINT billing_transactions_category_check CHECK (category IN (''model'',''tool'',''image'',''video'',''environment'',''asr''))',rel);
 END LOOP;
 FOR rel IN SELECT source_relation FROM billing_ledger_partition_state UNION SELECT target_relation FROM billing_ledger_partition_state LOOP
  EXECUTE format('ALTER TABLE %s DROP CONSTRAINT IF EXISTS credit_ledger_entries_category_check',rel);
  FOR child IN SELECT relid FROM pg_partition_tree(rel) WHERE level>0 ORDER BY level LOOP
   EXECUTE format('ALTER TABLE %s DROP CONSTRAINT IF EXISTS credit_ledger_entries_category_check',child);
  END LOOP;
  EXECUTE format('ALTER TABLE %s ADD CONSTRAINT credit_ledger_entries_category_check CHECK (category IN (''model'',''tool'',''image'',''video'',''environment'',''asr'',''other''))',rel);
 END LOOP;
END $$;

CREATE TABLE asr_calls (
    id uuid PRIMARY KEY REFERENCES billing_transactions_keys(id),
    asr_session_id uuid NOT NULL UNIQUE,
    user_id uuid NOT NULL REFERENCES users(id),
    model_id uuid NOT NULL REFERENCES models(id),
    effective_max_seconds integer NOT NULL CHECK (effective_max_seconds BETWEEN 1 AND 120),
    input_pcm_bytes bigint NOT NULL DEFAULT 0 CHECK (input_pcm_bytes BETWEEN 0 AND effective_max_seconds * 32000 AND input_pcm_bytes % 2 = 0),
    audio_ms bigint NOT NULL DEFAULT 0 CHECK (audio_ms BETWEEN 0 AND input_pcm_bytes / 32),
    status text NOT NULL DEFAULT 'active' CHECK(status IN ('active','delivering','written','failed','cancelled')),
    error_code text NOT NULL DEFAULT '',
    reason text NOT NULL DEFAULT '',
    provider_task_id text NOT NULL DEFAULT '',
    storage_proxy text NOT NULL DEFAULT '',
    cleanup_at timestamptz,
    provider_audio_ms bigint,
    started_at timestamptz NOT NULL DEFAULT now(),
    completed_at timestamptz,
    expires_at timestamptz NOT NULL DEFAULT (now()+interval '6 minutes')
);
CREATE UNIQUE INDEX asr_calls_active ON asr_calls(user_id) WHERE status IN ('active','delivering');
CREATE INDEX asr_calls_expiry ON asr_calls(expires_at) WHERE status IN ('active','delivering');
CREATE INDEX asr_calls_user_time ON asr_calls(user_id,started_at DESC);
CREATE INDEX asr_calls_cleanup ON asr_calls(cleanup_at) WHERE cleanup_at IS NOT NULL;
