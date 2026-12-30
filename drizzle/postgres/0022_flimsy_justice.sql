CREATE TABLE "health_costs" (
	"id" text PRIMARY KEY NOT NULL,
	"user_id" text NOT NULL,
	"person_id" text NOT NULL,
	"bill_id" text,
	"treatment_date" text NOT NULL,
	"provider" text NOT NULL,
	"amount" bigint NOT NULL,
	"coverage" text NOT NULL,
	"payer" text NOT NULL,
	"submitted_on" text,
	"franchise_part" bigint,
	"co_payment" bigint,
	"not_covered" bigint,
	"refund_transaction_id" text,
	"refunded" boolean DEFAULT false NOT NULL,
	"note" text,
	"created_at" timestamp (3) with time zone DEFAULT clock_timestamp() NOT NULL,
	"updated_at" timestamp (3) with time zone DEFAULT clock_timestamp() NOT NULL
);
--> statement-breakpoint
CREATE TABLE "health_franchises" (
	"id" text PRIMARY KEY NOT NULL,
	"user_id" text NOT NULL,
	"person_id" text NOT NULL,
	"year" bigint NOT NULL,
	"amount" bigint NOT NULL,
	"created_at" timestamp (3) with time zone DEFAULT clock_timestamp() NOT NULL,
	"updated_at" timestamp (3) with time zone DEFAULT clock_timestamp() NOT NULL
);
--> statement-breakpoint
CREATE TABLE "health_people" (
	"id" text PRIMARY KEY NOT NULL,
	"user_id" text NOT NULL,
	"name" text NOT NULL,
	"birth_year" bigint,
	"created_at" timestamp (3) with time zone DEFAULT clock_timestamp() NOT NULL,
	"updated_at" timestamp (3) with time zone DEFAULT clock_timestamp() NOT NULL
);
--> statement-breakpoint
ALTER TABLE "health_costs" ADD CONSTRAINT "health_costs_user_id_users_id_fk" FOREIGN KEY ("user_id") REFERENCES "public"."users"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "health_costs" ADD CONSTRAINT "health_costs_person_id_health_people_id_fk" FOREIGN KEY ("person_id") REFERENCES "public"."health_people"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "health_costs" ADD CONSTRAINT "health_costs_bill_id_bills_id_fk" FOREIGN KEY ("bill_id") REFERENCES "public"."bills"("id") ON DELETE set null ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "health_costs" ADD CONSTRAINT "health_costs_refund_transaction_id_transactions_id_fk" FOREIGN KEY ("refund_transaction_id") REFERENCES "public"."transactions"("id") ON DELETE set null ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "health_franchises" ADD CONSTRAINT "health_franchises_user_id_users_id_fk" FOREIGN KEY ("user_id") REFERENCES "public"."users"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "health_franchises" ADD CONSTRAINT "health_franchises_person_id_health_people_id_fk" FOREIGN KEY ("person_id") REFERENCES "public"."health_people"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "health_people" ADD CONSTRAINT "health_people_user_id_users_id_fk" FOREIGN KEY ("user_id") REFERENCES "public"."users"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
CREATE INDEX "health_costs_user_date_idx" ON "health_costs" USING btree ("user_id","treatment_date");--> statement-breakpoint
CREATE INDEX "health_costs_person_id_idx" ON "health_costs" USING btree ("person_id");--> statement-breakpoint
CREATE INDEX "health_costs_bill_id_idx" ON "health_costs" USING btree ("bill_id");--> statement-breakpoint
CREATE INDEX "health_costs_refund_transaction_id_idx" ON "health_costs" USING btree ("refund_transaction_id");--> statement-breakpoint
CREATE UNIQUE INDEX "health_franchises_person_year_uq" ON "health_franchises" USING btree ("person_id","year");--> statement-breakpoint
CREATE INDEX "health_franchises_user_id_idx" ON "health_franchises" USING btree ("user_id");--> statement-breakpoint
CREATE UNIQUE INDEX "health_people_user_name_uq" ON "health_people" USING btree ("user_id","name");