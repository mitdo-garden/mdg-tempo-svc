-- Media upload support via S3 object keys (bucket remains config-only).
ALTER TABLE media
  ADD COLUMN source VARCHAR(16) NOT NULL DEFAULT 'link' AFTER kind,
  ADD COLUMN object_key VARCHAR(1024) NOT NULL DEFAULT '' AFTER url,
  ADD COLUMN file_name VARCHAR(255) NOT NULL DEFAULT '' AFTER object_key,
  ADD COLUMN mime_type VARCHAR(128) NOT NULL DEFAULT '' AFTER file_name,
  ADD COLUMN size_bytes BIGINT NOT NULL DEFAULT 0 AFTER mime_type,
  ADD KEY idx_media_object_key (object_key(191));
