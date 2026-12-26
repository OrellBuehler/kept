CREATE TABLE "pension_certificates" (
	"id" text PRIMARY KEY NOT NULL,
	"user_id" text NOT NULL,
	"account_id" text NOT NULL,
	"as_of" text NOT NULL,
	"savings" bigint NOT NULL,
	"projected" bigint NOT NULL,
	"interest_bps" bigint NOT NULL,
	"yearly_pension" bigint,
	"max_buy_in" bigint,
	"home_withdrawal" bigint,
	"created_at" timestamp (3) with time zone DEFAULT clock_timestamp() NOT NULL,
	"updated_at" timestamp (3) with time zone DEFAULT clock_timestamp() NOT NULL
);
--> statement-breakpoint
CREATE TABLE "pension_early_values" (
	"id" text PRIMARY KEY NOT NULL,
	"user_id" text NOT NULL,
	"certificate_id" text NOT NULL,
	"age" bigint NOT NULL,
	"capital" bigint NOT NULL,
	"yearly_pension" bigint,
	"created_at" timestamp (3) with time zone DEFAULT clock_timestamp() NOT NULL,
	"updated_at" timestamp (3) with time zone DEFAULT clock_timestamp() NOT NULL
);
--> statement-breakpoint
CREATE TABLE "pension_profiles" (
	"id" text PRIMARY KEY NOT NULL,
	"user_id" text NOT NULL,
	"birth_month" text,
	"ahv_source" text,
	"ahv_monthly" bigint,
	"ahv_income" bigint,
	"ahv_missing_years" bigint DEFAULT 0 NOT NULL,
	"monthly_spending" bigint,
	"created_at" timestamp (3) with time zone DEFAULT clock_timestamp() NOT NULL,
	"updated_at" timestamp (3) with time zone DEFAULT clock_timestamp() NOT NULL
);
--> statement-breakpoint
ALTER TABLE "pension_certificates" ADD CONSTRAINT "pension_certificates_user_id_users_id_fk" FOREIGN KEY ("user_id") REFERENCES "public"."users"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "pension_certificates" ADD CONSTRAINT "pension_certificates_account_id_accounts_id_fk" FOREIGN KEY ("account_id") REFERENCES "public"."accounts"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "pension_early_values" ADD CONSTRAINT "pension_early_values_user_id_users_id_fk" FOREIGN KEY ("user_id") REFERENCES "public"."users"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "pension_early_values" ADD CONSTRAINT "pension_early_values_certificate_id_pension_certificates_id_fk" FOREIGN KEY ("certificate_id") REFERENCES "public"."pension_certificates"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "pension_profiles" ADD CONSTRAINT "pension_profiles_user_id_users_id_fk" FOREIGN KEY ("user_id") REFERENCES "public"."users"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
CREATE UNIQUE INDEX "pension_certificates_account_date_uq" ON "pension_certificates" USING btree ("account_id","as_of");--> statement-breakpoint
CREATE INDEX "pension_certificates_user_id_idx" ON "pension_certificates" USING btree ("user_id");--> statement-breakpoint
CREATE UNIQUE INDEX "pension_early_values_certificate_age_uq" ON "pension_early_values" USING btree ("certificate_id","age");--> statement-breakpoint
CREATE INDEX "pension_early_values_user_id_idx" ON "pension_early_values" USING btree ("user_id");--> statement-breakpoint
CREATE UNIQUE INDEX "pension_profiles_user_id_uq" ON "pension_profiles" USING btree ("user_id");