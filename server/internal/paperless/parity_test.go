package paperless

import (
	"context"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.OnReset(ResetWebhookState)
	RetryDelays = nil
	skip := parity.Skip{
		"integrations/paperless.registerPaperless":         "registers listeners and a timer; covered by TestStart",
		"integrations/paperless.unregisterPaperless":       "stops listeners and a timer; covered by TestStart",
		"integrations/paperless/client.classifyFetchError": "the argument is a JavaScript error object; covered by TestClassifyFetchError",
		"integrations/paperless/webhook.resetWebhookState": "forgets the limiters of the recording process",
		"integrations/paperless/sync.isSyncing":            "asks while a sync runs inside the recording process; covered by TestSyncRunsOneAtATime",
		"integrations/paperless/connection.saveConnection @ connection > reports a connection created by a concurrent save as a conflict #1": "a race the recorder produced: two saves at once; covered by TestSavingTwiceAtOnce",
	}
	// Calls that need answers from Paperless.
	for _, id := range []string{
		"integrations/paperless/connection.listCustomFields @ connection > lists tags, saved views (flagging unsupported ones) and custom fields",
		"integrations/paperless/connection.listSavedViews @ connection > lists tags, saved views (flagging unsupported ones) and custom fields",
		"integrations/paperless/connection.listTags @ connection > lists tags, saved views (flagging unsupported ones) and custom fields",
		"integrations/paperless/connection.resolveSource @ connection > resolves tag and saved view names and reports unknown ids #1",
		"integrations/paperless/connection.resolveSource @ connection > resolves tag and saved view names and reports unknown ids #2",
		"integrations/paperless/connection.testConnection @ connection > tests the connection and records version information",
		"integrations/paperless/connection.testConnection @ connection > warns about servers older than 2.16 and remembers a negotiated version 10",
		"integrations/paperless/connection.testConnection @ connection > stores a failure code when the test fails",
		"integrations/paperless/identity.saveConnectionVerified @ saveConnectionVerified > keeps the links when the new address serves the same documents",
		"integrations/paperless/identity.saveConnectionVerified @ saveConnectionVerified > accepts the move when only some sampled documents still match",
		"integrations/paperless/identity.saveConnectionVerified @ saveConnectionVerified > refuses an address whose documents are missing",
		"integrations/paperless/identity.saveConnectionVerified @ saveConnectionVerified > refuses an address that serves other content under the same numbers",
		"saveConnectionVerified > reports a rejected token on the new address",
		"saveConnectionVerified > samples at most three documents",
		"pushBill > pushes again after the bill changed",
		"pushBill > does not write when Paperless says the user cannot change the document",
		"integrations/paperless/push.pushBill @ pushBill > remembers a read-only result instead of asking Paperless every time #1",
		"integrations/paperless/push.pushBill @ pushBill > remembers a read-only result instead of asking Paperless every time #3",
		"pushBill > forgets the read-only marker when the document changes in Paperless",
		"pushBill > treats a document gone from Paperless as skipped",
		"integrations/paperless/reports.resolvePendingUploads @ uploadReport > stays pending when the task does not finish, and a later call settles it without re-uploading",
		"integrations/paperless/scheduler.runCatchUp @ scheduler > catch-up syncs every enabled connection and skips disabled ones",
		"scheduler > a failing connection does not stop the others",
		"integrations/paperless/sync.syncConnection @ saveConnectionVerified > keeps the links when the new address serves the same documents",
		"integrations/paperless/sync.syncConnection @ saveConnectionVerified > never contacts a private address the user may not use",
		"integrations/paperless/sync.syncConnection @ saveConnectionVerified > never contacts a private address when the permission flag is omitted",
		"integrations/paperless/sync.syncConnection @ saveConnectionVerified > does not send the stored token to another host",
		"integrations/paperless/sync.syncConnection @ saveConnectionVerified > asks for the token again instead of failing when the stored one cannot be decrypted",
		"integrations/paperless/sync.syncConnection @ saveConnectionVerified > accepts the move when only some sampled documents still match",
		"integrations/paperless/sync.syncConnection @ saveConnectionVerified > refuses an address whose documents are missing",
		"integrations/paperless/sync.syncConnection @ saveConnectionVerified > refuses an address that serves other content under the same numbers",
		"integrations/paperless/sync.syncConnection @ saveConnectionVerified > reports an unreachable address instead of keeping the links",
		"integrations/paperless/sync.syncConnection @ saveConnectionVerified > does not check anything when the user says it is a different server",
		"integrations/paperless/sync.syncConnection @ saveConnectionVerified > does not check when the address is unchanged",
		"integrations/paperless/sync.syncConnection @ saveConnectionVerified > does not check a connection without imported documents",
		"integrations/paperless/sync.syncConnection @ saveConnectionVerified > only samples the current user's documents",
		"pushBill > pushes the mapped values as a merge (modify_custom_fields) when a bill is imported",
		"pushBill > leaves the modified time of its own write alone on the next sync",
		"integrations/paperless/sync.syncConnection @ pushBill > with KEPT_ALLOW_PRIVATE_NETWORK cleared > a member's stored private connection is not written to",
		"integrations/paperless/sync.syncConnection @ pushBill > with KEPT_ALLOW_PRIVATE_NETWORK cleared > the listener-safe push records the failure by code and sends nothing",
		"integrations/paperless/sync.syncConnection @ pushBill > skips the call when nothing changed",
		"pushBill > follows bill events when the listener is registered",
		"integrations/paperless/sync.syncConnection @ pushBill > remembers a read-only result instead of asking Paperless every time",
		"integrations/paperless/sync.syncConnection @ pushBill > skips bills without a link, without a mapping and on disabled connections",
		"integrations/paperless/sync.syncConnection @ pushBill > the safe variant records failures by code and never throws",
		"integrations/paperless/sync.syncConnection @ pushBill > does not touch another user's documents",
		"integrations/paperless/sync.syncConnection @ syncConnection > with KEPT_ALLOW_PRIVATE_NETWORK cleared > an administrator is allowed, and blocked from the next sync after losing the role #1",
		"integrations/paperless/sync.syncConnection @ syncConnection > imports tagged PDFs as bills with an external reference and a stored document",
		"syncConnection > auto-matches an imported bill against a payment that is already booked",
		"syncConnection > does not duplicate on re-sync and does not download unchanged documents again",
		"syncConnection > uses a saved view's rules as the source and re-reads them each time",
		"integrations/paperless/sync.syncConnection @ syncConnection > stops with a clear code for a saved view it cannot apply",
		"integrations/paperless/sync.syncConnection @ syncConnection > reports a missing source and a rejected token without throwing #2",
		"syncConnection > follows pagination, ignoring hosts named in next links",
		"integrations/paperless/sync.syncConnection @ syncConnection > moves the watermark and asks only for newer documents with a five minute overlap",
		"integrations/paperless/sync.syncConnection @ syncConnection > stops the run on connection-level problems without moving the watermark, and retries later",
		"integrations/paperless/sync.syncConnection @ syncConnection > a document Paperless cannot serve is recorded and does not block later ones",
		"integrations/paperless/sync.syncConnection @ syncConnection > a transient 502 leaves the document pending and retries it on the next run",
		"integrations/paperless/sync.syncConnection @ syncConnection > a transient 503 leaves the document pending and retries it on the next run",
		"integrations/paperless/sync.syncConnection @ syncConnection > a transient 429 leaves the document pending and retries it on the next run",
		"integrations/paperless/sync.syncConnection @ syncConnection > a transient 408 leaves the document pending and retries it on the next run",
		"integrations/paperless/sync.syncConnection @ syncConnection > a download that times out leaves that document pending while later ones still sync",
		"integrations/paperless/sync.syncConnection @ syncConnection > still stops the run when every download fails to connect",
		"integrations/paperless/sync.syncConnection @ syncConnection > gives up on a document that keeps failing after the attempt cap and releases the watermark",
		"integrations/paperless/sync.syncConnection @ syncConnection > gives up on a document that has been failing for a day",
		"syncConnection > keeps permanent client errors failed until the document changes",
		"syncConnection > records a failure with a reason for documents without bill data and keeps no file",
		"syncConnection > imports a bill with only a creditor and marks it for review",
		"syncConnection > swaps the stored file when the document changed, keeping the bill",
		"syncConnection > only touches modified when the metadata changed but the file did not",
		"syncConnection > does not bring back a bill the user deleted",
		"integrations/paperless/sync.syncConnection @ syncConnection > links the existing bill instead of importing a duplicate after reconnecting",
		"integrations/paperless/sync.syncConnection @ syncConnection > does not bring back a deleted bill after reconnecting",
		"integrations/paperless/sync.syncConnection @ syncConnection > does not bring back a deleted bill after moving to another address and back",
		"integrations/paperless/sync.syncConnection @ syncConnection > changing the address keeps the links, the watermark and the bill urls",
		"integrations/paperless/sync.syncConnection @ syncConnection > does not duplicate any bill after the address changed",
		"integrations/paperless/sync.syncConnection @ syncConnection > keeps a legacy connection (no stored key) on the key its bills already have",
		"integrations/paperless/sync.syncConnection @ syncConnection > a different instance resets links and watermark and gets a fresh key",
		"syncConnection > skips documents that are not PDFs, using the archive version of images",
	} {
		skip[id] = "the answers come from a fake Paperless server inside the recording process; covered by the tests against a fake server"
	}
	// A "different server" reset makes a random key.
	for _, id := range []string{
		"integrations/paperless/connection.saveConnection @ syncConnection > a different instance resets links and watermark and gets a fresh key",
		"integrations/paperless/connection.saveConnection @ syncConnection > moving back to an earlier address after a different-server reset restores that address's key #1",
		"integrations/paperless/connection.saveConnection @ syncConnection > a different-server reset to a remembered address still gets a fresh key #2",
		"integrations/paperless/connection.saveConnection @ syncConnection > a reset at the same address still gets a fresh key",
		"integrations/paperless/connection.saveConnection @ syncConnection > reconnecting after a different-server reset reuses the key and creates no duplicates",
		"integrations/paperless/connection.saveConnection @ syncConnection > does not reuse another user's remembered key",
		"integrations/paperless/identity.saveConnectionVerified @ saveConnectionVerified > does not check anything when the user says it is a different server",
	} {
		skip[id] = "the new instance key is random; covered by TestNewServerStartsOver"
	}
	parity.Run(t, parity.Funcs{
		"integrations/paperless/client.messageForCode":                  MessageForCode,
		"integrations/paperless/client.normalizeBaseUrl":                NormalizeBaseURL,
		"integrations/paperless/connection.deleteConnection":            DeleteConnection,
		"integrations/paperless/connection.externalRef":                 ExternalRef,
		"integrations/paperless/connection.getConnection":               GetConnection,
		"integrations/paperless/connection.getConnectionByWebhookToken": GetConnectionByWebhookToken,
		"integrations/paperless/connection.getConnectionRow":            GetConnectionRow,
		"integrations/paperless/connection.hashSecret":                  HashSecret,
		"integrations/paperless/connection.instanceKey":                 InstanceKey,
		"integrations/paperless/connection.isOlderThan":                 IsOlderThan,
		"integrations/paperless/connection.listCustomFields":            ListCustomFields,
		"integrations/paperless/connection.listSavedViews":              ListSavedViews,
		"integrations/paperless/connection.listTags":                    ListTags,
		"integrations/paperless/connection.resolveSource":               ResolveSource,
		"integrations/paperless/connection.rotateWebhookSecret":         RotateWebhookSecret,
		"integrations/paperless/connection.saveConnection":              SaveConnection,
		"integrations/paperless/connection.secretMatches": func(row ConnectionRow, presented string) bool {
			return SecretMatches(&row, presented)
		},
		"integrations/paperless/connection.testConnection":       TestConnection,
		"integrations/paperless/identity.saveConnectionVerified": SaveConnectionVerified,
		"integrations/paperless/push.buildPushPlan": func(bill bills.WithStatus, mapping FieldMapping) PushPlan {
			return BuildPushPlan(bill, mapping)
		},
		"integrations/paperless/push.hashPlan":                    HashPlan,
		"integrations/paperless/push.monetaryProblem":             MonetaryProblem,
		"integrations/paperless/push.monetaryString":              MonetaryString,
		"integrations/paperless/push.pushBill":                    PushBill,
		"integrations/paperless/reports.interpretTask":            InterpretTask,
		"integrations/paperless/reports.listUploads":              ListUploads,
		"integrations/paperless/reports.resolvePendingUploads":    func(ctx context.Context, userID string) (int, error) { return ResolvePendingUploads(ctx, userID) },
		"integrations/paperless/saved-views.translateFilterRules": TranslateFilterRules,
		"integrations/paperless/scheduler.runCatchUp":             func(ctx context.Context) error { return RunCatchUp(ctx, 0) },
		"integrations/paperless/setup.webhookUrl":                 WebhookURL,
		"integrations/paperless/setup.workflowRecipe":             WorkflowRecipe,
		"integrations/paperless/sync.syncConnection":              SyncConnection,
	}, skip)
}
