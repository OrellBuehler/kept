CREATE TABLE "payment_file_items" (
	"id" text PRIMARY KEY NOT NULL,
	"user_id" text NOT NULL,
	"payment_file_id" text NOT NULL,
	"bill_id" text NOT NULL,
	"amount" bigint NOT NULL,
	"currency" text NOT NULL,
	"execution_date" text NOT NULL,
	"end_to_end_id" text NOT NULL,
	"created_at" timestamp (3) with time zone DEFAULT clock_timestamp() NOT NULL,
	"updated_at" timestamp (3) with time zone DEFAULT clock_timestamp() NOT NULL
);
--> statement-breakpoint
CREATE TABLE "payment_files" (
	"id" text PRIMARY KEY NOT NULL,
	"user_id" text NOT NULL,
	"account_id" text NOT NULL,
	"message_id" text NOT NULL,
	"execution_date" text,
	"debtor_name" text NOT NULL,
	"count" bigint NOT NULL,
	"seq" bigint NOT NULL,
	"created_at" timestamp (3) with time zone DEFAULT clock_timestamp() NOT NULL,
	"updated_at" timestamp (3) with time zone DEFAULT clock_timestamp() NOT NULL
);
--> statement-breakpoint
ALTER TABLE "bills" ADD COLUMN "creditor_street" text;--> statement-breakpoint
ALTER TABLE "bills" ADD COLUMN "creditor_house_number" text;--> statement-breakpoint
ALTER TABLE "bills" ADD COLUMN "creditor_postal_code" text;--> statement-breakpoint
ALTER TABLE "bills" ADD COLUMN "creditor_town" text;--> statement-breakpoint
ALTER TABLE "bills" ADD COLUMN "creditor_country" text;--> statement-breakpoint
ALTER TABLE "payment_file_items" ADD CONSTRAINT "payment_file_items_user_id_users_id_fk" FOREIGN KEY ("user_id") REFERENCES "public"."users"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "payment_file_items" ADD CONSTRAINT "payment_file_items_payment_file_id_payment_files_id_fk" FOREIGN KEY ("payment_file_id") REFERENCES "public"."payment_files"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "payment_file_items" ADD CONSTRAINT "payment_file_items_bill_id_bills_id_fk" FOREIGN KEY ("bill_id") REFERENCES "public"."bills"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "payment_files" ADD CONSTRAINT "payment_files_user_id_users_id_fk" FOREIGN KEY ("user_id") REFERENCES "public"."users"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "payment_files" ADD CONSTRAINT "payment_files_account_id_accounts_id_fk" FOREIGN KEY ("account_id") REFERENCES "public"."accounts"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
CREATE UNIQUE INDEX "payment_file_items_file_bill_uq" ON "payment_file_items" USING btree ("payment_file_id","bill_id");--> statement-breakpoint
CREATE INDEX "payment_file_items_user_id_idx" ON "payment_file_items" USING btree ("user_id");--> statement-breakpoint
CREATE INDEX "payment_file_items_bill_id_idx" ON "payment_file_items" USING btree ("bill_id");--> statement-breakpoint
CREATE INDEX "payment_files_user_id_idx" ON "payment_files" USING btree ("user_id");--> statement-breakpoint
CREATE INDEX "payment_files_account_id_idx" ON "payment_files" USING btree ("account_id");