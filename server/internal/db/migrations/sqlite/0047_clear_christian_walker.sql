CREATE TABLE `transaction_documents` (
	`id` text PRIMARY KEY NOT NULL,
	`user_id` text NOT NULL,
	`transaction_id` text NOT NULL,
	`document_id` text NOT NULL,
	`seq` integer NOT NULL,
	`created_at` integer DEFAULT (unixepoch('subsec') * 1000) NOT NULL,
	`updated_at` integer DEFAULT (unixepoch('subsec') * 1000) NOT NULL,
	FOREIGN KEY (`user_id`) REFERENCES `users`(`id`) ON UPDATE no action ON DELETE cascade,
	FOREIGN KEY (`transaction_id`) REFERENCES `transactions`(`id`) ON UPDATE no action ON DELETE cascade,
	FOREIGN KEY (`document_id`) REFERENCES `documents`(`id`) ON UPDATE no action ON DELETE cascade
);
--> statement-breakpoint
CREATE UNIQUE INDEX `transaction_documents_pair_uq` ON `transaction_documents` (`transaction_id`,`document_id`);--> statement-breakpoint
CREATE INDEX `transaction_documents_user_id_idx` ON `transaction_documents` (`user_id`);--> statement-breakpoint
CREATE INDEX `transaction_documents_transaction_id_idx` ON `transaction_documents` (`transaction_id`);--> statement-breakpoint
CREATE INDEX `transaction_documents_document_id_idx` ON `transaction_documents` (`document_id`);