ALTER TABLE models ADD COLUMN asr_config jsonb, ADD COLUMN asr_pricing jsonb;
ALTER TABLE models ADD CONSTRAINT models_asr_fields_check CHECK (
    kind = 'asr' OR (asr_config IS NULL AND asr_pricing IS NULL));
ALTER TABLE models
    DROP CONSTRAINT models_protocol_check,
    ADD CONSTRAINT models_protocol_check CHECK (protocol IN (
        'openai_chat_completions', 'openai_responses', 'anthropic', 'image_generation', 'video_generation', 'openai_embeddings', 'asr_realtime_ws', 'asr_batch_http')),
    DROP CONSTRAINT models_kind_check,
    ADD CONSTRAINT models_kind_check CHECK (kind IN ('text', 'image', 'video', 'embedding', 'asr')),
    DROP CONSTRAINT models_kind_config_check,
    ADD CONSTRAINT models_kind_config_check CHECK (
        (kind = 'text' AND provider = 'passthrough'
            AND protocol IN ('openai_chat_completions', 'openai_responses', 'anthropic')
            AND image_config IS NULL AND image_pricing IS NULL
            AND video_config IS NULL AND video_pricing IS NULL
            AND embedding_config IS NULL)
        OR (kind = 'image' AND provider <> 'passthrough' AND protocol = 'image_generation'
            AND image_config IS NOT NULL AND image_pricing IS NOT NULL
            AND video_config IS NULL AND video_pricing IS NULL
            AND embedding_config IS NULL
            AND advanced_config = '{}'::jsonb AND credit_multiplier = 1)
        OR (kind = 'video' AND provider IN ('xai', 'minimax', 'volcengine', 'agnes') AND protocol = 'video_generation'
            AND image_config IS NULL AND image_pricing IS NULL
            AND video_config IS NOT NULL AND video_pricing IS NOT NULL
            AND embedding_config IS NULL
            AND advanced_config = '{}'::jsonb AND credit_multiplier = 1)
        OR (kind = 'embedding' AND provider = 'passthrough' AND protocol = 'openai_embeddings'
            AND embedding_config IS NOT NULL
            AND image_config IS NULL AND image_pricing IS NULL
            AND video_config IS NULL AND video_pricing IS NULL
            AND advanced_config = '{}'::jsonb)
        OR (kind = 'asr' AND ownership_type = 'system'
            AND (provider, model_id, protocol) IN (
                ('baizhiyun', 'speech-to-text', 'asr_realtime_ws'),
                ('aliyun_dashscope', 'paraformer-realtime-v2', 'asr_realtime_ws'),
                ('volcengine', 'bigmodel', 'asr_realtime_ws'),
                ('aliyun_dashscope', 'fun-asr', 'asr_batch_http'),
                ('deepseek', 'deepseek-asr', 'asr_batch_http'))
            AND image_config IS NULL AND image_pricing IS NULL
            AND video_config IS NULL AND video_pricing IS NULL
            AND embedding_config IS NULL AND advanced_config = '{}'::jsonb
            AND NOT (provider_options ?| ARRAY['api_key','app_key','access_key'])
            AND asr_config IS NOT NULL AND jsonb_typeof(asr_config) = 'object'
            AND asr_pricing IS NOT NULL AND jsonb_typeof(asr_pricing) = 'object'
            AND COALESCE((asr_config->>'max_duration_seconds')::int BETWEEN 1 AND 120, false)
            AND COALESCE((asr_pricing->>'audio_credits_per_minute')::numeric >= 0, false))
    );
ALTER TABLE settings DROP CONSTRAINT settings_key_check,
    ADD CONSTRAINT settings_key_check CHECK (key IN ('branding','authentication','email','billing','session_reporting','proxies','mcp','model_network','member_resource_policy','kb_concurrency','object_storage','asr'));
