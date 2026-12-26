ALTER TABLE "users" ADD COLUMN "second_factor_failures" bigint DEFAULT 0 NOT NULL;--> statement-breakpoint
ALTER TABLE "users" ADD COLUMN "second_factor_failures_since" timestamp (3) with time zone;