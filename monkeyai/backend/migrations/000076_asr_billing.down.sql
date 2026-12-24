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
  EXECUTE format('ALTER TABLE %s ADD CONSTRAINT billing_transactions_category_check CHECK (category IN (''model'',''tool'',''image'',''video'',''environment''))',rel);
 END LOOP;
 FOR rel IN SELECT source_relation FROM billing_ledger_partition_state UNION SELECT target_relation FROM billing_ledger_partition_state LOOP
  EXECUTE format('ALTER TABLE %s DROP CONSTRAINT IF EXISTS credit_ledger_entries_category_check',rel);
  FOR child IN SELECT relid FROM pg_partition_tree(rel) WHERE level>0 ORDER BY level LOOP
   EXECUTE format('ALTER TABLE %s DROP CONSTRAINT IF EXISTS credit_ledger_entries_category_check',child);
  END LOOP;
  EXECUTE format('ALTER TABLE %s ADD CONSTRAINT credit_ledger_entries_category_check CHECK (category IN (''model'',''tool'',''image'',''video'',''environment'',''other''))',rel);
 END LOOP;
END $$;

DROP TABLE asr_calls;
