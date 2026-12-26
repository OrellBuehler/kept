CREATE TABLE `payment_file_items` (
	`id` text PRIMARY KEY NOT NULL,
	`user_id` text NOT NULL,
	`payment_file_id` text NOT NULL,
	`bill_id` text NOT NULL,
	`amount` integer NOT NULL,
	`currency` text NOT NULL,
	`execution_date` text NOT NULL,
	`end_to_end_id` text NOT NULL,
	`created_at` integer DEFAULT (unixepoch('subsec') * 1000) NOT NULL,
	`updated_at` integer DEFAULT (unixepoch('subsec') * 1000) NOT NULL,
	FOREIGN KEY (`user_id`) REFERENCES `users`(`id`) ON UPDATE no action ON DELETE cascade,
	FOREIGN KEY (`payment_file_id`) REFERENCES `payment_files`(`id`) ON UPDATE no action ON DELETE cascade,
	FOREIGN KEY (`bill_id`) REFERENCES `bills`(`id`) ON UPDATE no action ON DELETE cascade
);
--> statement-breakpoint
CREATE UNIQUE INDEX `payment_file_items_file_bill_uq` ON `payment_file_items` (`payment_file_id`,`bill_id`);--> statement-breakpoint
CREATE INDEX `payment_file_items_user_id_idx` ON `payment_file_items` (`user_id`);--> statement-breakpoint
CREATE INDEX `payment_file_items_bill_id_idx` ON `payment_file_items` (`bill_id`);--> statement-breakpoint
CREATE TABLE `payment_files` (
	`id` text PRIMARY KEY NOT NULL,
	`user_id` text NOT NULL,
	`account_id` text NOT NULL,
	`message_id` text NOT NULL,
	`execution_date` text,
	`debtor_name` text NOT NULL,
	`count` integer NOT NULL,
	`seq` integer NOT NULL,
	`created_at` integer DEFAULT (unixepoch('subsec') * 1000) NOT NULL,
	`updated_at` integer DEFAULT (unixepoch('subsec') * 1000) NOT NULL,
	FOREIGN KEY (`user_id`) REFERENCES `users`(`id`) ON UPDATE no action ON DELETE cascade,
	FOREIGN KEY (`account_id`) REFERENCES `accounts`(`id`) ON UPDATE no action ON DELETE cascade
);
--> statement-breakpoint
CREATE INDEX `payment_files_user_id_idx` ON `payment_files` (`user_id`);--> statement-breakpoint
CREATE INDEX `payment_files_account_id_idx` ON `payment_files` (`account_id`);--> statement-breakpoint
ALTER TABLE `bills` ADD `creditor_street` text;--> statement-breakpoint
ALTER TABLE `bills` ADD `creditor_house_number` text;--> statement-breakpoint
ALTER TABLE `bills` ADD `creditor_postal_code` text;--> statement-breakpoint
ALTER TABLE `bills` ADD `creditor_town` text;--> statement-breakpoint
ALTER TABLE `bills` ADD `creditor_country` text;