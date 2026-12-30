CREATE TABLE `health_costs` (
	`id` text PRIMARY KEY NOT NULL,
	`user_id` text NOT NULL,
	`person_id` text NOT NULL,
	`bill_id` text,
	`treatment_date` text NOT NULL,
	`provider` text NOT NULL,
	`amount` integer NOT NULL,
	`coverage` text NOT NULL,
	`payer` text NOT NULL,
	`submitted_on` text,
	`franchise_part` integer,
	`co_payment` integer,
	`not_covered` integer,
	`refund_transaction_id` text,
	`refunded` integer DEFAULT false NOT NULL,
	`note` text,
	`created_at` integer DEFAULT (unixepoch('subsec') * 1000) NOT NULL,
	`updated_at` integer DEFAULT (unixepoch('subsec') * 1000) NOT NULL,
	FOREIGN KEY (`user_id`) REFERENCES `users`(`id`) ON UPDATE no action ON DELETE cascade,
	FOREIGN KEY (`person_id`) REFERENCES `health_people`(`id`) ON UPDATE no action ON DELETE cascade,
	FOREIGN KEY (`bill_id`) REFERENCES `bills`(`id`) ON UPDATE no action ON DELETE set null,
	FOREIGN KEY (`refund_transaction_id`) REFERENCES `transactions`(`id`) ON UPDATE no action ON DELETE set null
);
--> statement-breakpoint
CREATE INDEX `health_costs_user_date_idx` ON `health_costs` (`user_id`,`treatment_date`);--> statement-breakpoint
CREATE INDEX `health_costs_person_id_idx` ON `health_costs` (`person_id`);--> statement-breakpoint
CREATE INDEX `health_costs_bill_id_idx` ON `health_costs` (`bill_id`);--> statement-breakpoint
CREATE INDEX `health_costs_refund_transaction_id_idx` ON `health_costs` (`refund_transaction_id`);--> statement-breakpoint
CREATE TABLE `health_franchises` (
	`id` text PRIMARY KEY NOT NULL,
	`user_id` text NOT NULL,
	`person_id` text NOT NULL,
	`year` integer NOT NULL,
	`amount` integer NOT NULL,
	`created_at` integer DEFAULT (unixepoch('subsec') * 1000) NOT NULL,
	`updated_at` integer DEFAULT (unixepoch('subsec') * 1000) NOT NULL,
	FOREIGN KEY (`user_id`) REFERENCES `users`(`id`) ON UPDATE no action ON DELETE cascade,
	FOREIGN KEY (`person_id`) REFERENCES `health_people`(`id`) ON UPDATE no action ON DELETE cascade
);
--> statement-breakpoint
CREATE UNIQUE INDEX `health_franchises_person_year_uq` ON `health_franchises` (`person_id`,`year`);--> statement-breakpoint
CREATE INDEX `health_franchises_user_id_idx` ON `health_franchises` (`user_id`);--> statement-breakpoint
CREATE TABLE `health_people` (
	`id` text PRIMARY KEY NOT NULL,
	`user_id` text NOT NULL,
	`name` text NOT NULL,
	`birth_year` integer,
	`created_at` integer DEFAULT (unixepoch('subsec') * 1000) NOT NULL,
	`updated_at` integer DEFAULT (unixepoch('subsec') * 1000) NOT NULL,
	FOREIGN KEY (`user_id`) REFERENCES `users`(`id`) ON UPDATE no action ON DELETE cascade
);
--> statement-breakpoint
CREATE UNIQUE INDEX `health_people_user_name_uq` ON `health_people` (`user_id`,`name`);