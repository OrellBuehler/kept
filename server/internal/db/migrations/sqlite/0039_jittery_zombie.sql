ALTER TABLE `paperless_documents` ADD `source_unverified` integer DEFAULT false NOT NULL;--> statement-breakpoint
ALTER TABLE `paperless_documents` ADD `stale_flagged_at` integer;