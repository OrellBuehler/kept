ALTER TABLE `notification_settings` ADD `cancel_by_enabled` integer DEFAULT true NOT NULL;--> statement-breakpoint
ALTER TABLE `notification_settings` ADD `cancel_by_days` integer DEFAULT 14 NOT NULL;--> statement-breakpoint
ALTER TABLE `recurring_series` ADD `cancel_by` text;