ALTER TABLE "api_tokens" ADD COLUMN "hidden_fields" json;--> statement-breakpoint
ALTER TABLE "mcp_connections" ADD COLUMN "hidden_fields" json;--> statement-breakpoint
ALTER TABLE "oauth_authorizations" ADD COLUMN "hidden_fields" json;