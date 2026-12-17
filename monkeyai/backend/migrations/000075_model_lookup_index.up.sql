CREATE INDEX models_model_id_idx ON models (model_id)
    WHERE deleted_at IS NULL AND enabled;
