CREATE TABLE `pension_certificates` (
	`id` text PRIMARY KEY NOT NULL,
	`user_id` text NOT NULL,
	`account_id` text NOT NULL,
	`as_of` text NOT NULL,
	`savings` integer NOT NULL,
	`projected` integer NOT NULL,
	`interest_bps` integer NOT NULL,
	`yearly_pension` integer,
	`max_buy_in` integer,
	`home_withdrawal` integer,
	`created_at` integer DEFAULT (unixepoch('subsec') * 1000) NOT NULL,
	`updated_at` integer DEFAULT (unixepoch('subsec') * 1000) NOT NULL,
	FOREIGN KEY (`user_id`) REFERENCES `users`(`id`) ON UPDATE no action ON DELETE cascade,
	FOREIGN KEY (`account_id`) REFERENCES `accounts`(`id`) ON UPDATE no action ON DELETE cascade
);
--> statement-breakpoint
CREATE UNIQUE INDEX `pension_certificates_account_date_uq` ON `pension_certificates` (`account_id`,`as_of`);--> statement-breakpoint
CREATE INDEX `pension_certificates_user_id_idx` ON `pension_certificates` (`user_id`);--> statement-breakpoint
CREATE TABLE `pension_early_values` (
	`id` text PRIMARY KEY NOT NULL,
	`user_id` text NOT NULL,
	`certificate_id` text NOT NULL,
	`age` integer NOT NULL,
	`capital` integer NOT NULL,
	`yearly_pension` integer,
	`created_at` integer DEFAULT (unixepoch('subsec') * 1000) NOT NULL,
	`updated_at` integer DEFAULT (unixepoch('subsec') * 1000) NOT NULL,
	FOREIGN KEY (`user_id`) REFERENCES `users`(`id`) ON UPDATE no action ON DELETE cascade,
	FOREIGN KEY (`certificate_id`) REFERENCES `pension_certificates`(`id`) ON UPDATE no action ON DELETE cascade
);
--> statement-breakpoint
CREATE UNIQUE INDEX `pension_early_values_certificate_age_uq` ON `pension_early_values` (`certificate_id`,`age`);--> statement-breakpoint
CREATE INDEX `pension_early_values_user_id_idx` ON `pension_early_values` (`user_id`);--> statement-breakpoint
CREATE TABLE `pension_profiles` (
	`id` text PRIMARY KEY NOT NULL,
	`user_id` text NOT NULL,
	`birth_month` text,
	`ahv_source` text,
	`ahv_monthly` integer,
	`ahv_income` integer,
	`ahv_missing_years` integer DEFAULT 0 NOT NULL,
	`monthly_spending` integer,
	`created_at` integer DEFAULT (unixepoch('subsec') * 1000) NOT NULL,
	`updated_at` integer DEFAULT (unixepoch('subsec') * 1000) NOT NULL,
	FOREIGN KEY (`user_id`) REFERENCES `users`(`id`) ON UPDATE no action ON DELETE cascade
);
--> statement-breakpoint
CREATE UNIQUE INDEX `pension_profiles_user_id_uq` ON `pension_profiles` (`user_id`);