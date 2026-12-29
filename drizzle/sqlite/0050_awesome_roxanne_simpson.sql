ALTER TABLE `change_log` ADD `actor_session` text;--> statement-breakpoint
ALTER TABLE `change_log` ADD `actor_address` text;--> statement-breakpoint
ALTER TABLE `change_log` ADD `actor_client` text;--> statement-breakpoint
CREATE INDEX `change_log_user_session_idx` ON `change_log` (`user_id`,`actor_session`,`seq`);