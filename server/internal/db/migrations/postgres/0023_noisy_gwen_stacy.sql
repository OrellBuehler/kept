ALTER TABLE "notification_settings" ADD COLUMN "cancel_by_enabled" boolean DEFAULT true NOT NULL;--> statement-breakpoint
ALTER TABLE "notification_settings" ADD COLUMN "cancel_by_days" bigint DEFAULT 14 NOT NULL;--> statement-breakpoint
ALTER TABLE "recurring_series" ADD COLUMN "cancel_by" text;