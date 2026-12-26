package paperless

import "strings"

const (
	secretHeaderName  = "X-Kept-Secret"
	webhookPathPrefix = "/api/public/paperless/"
)

func WebhookURL(origin, webhookToken string) string {
	return strings.TrimRight(origin, "/") + webhookPathPrefix + webhookToken
}

type WorkflowTrigger struct {
	Type      string  `json:"type"`
	FilterTag *string `json:"filterTag"`
}

type WorkflowAction struct {
	Type      string `json:"type"`
	Method    string `json:"method"`
	URL       string `json:"url"`
	UseParams bool   `json:"useParams"`
	AsJSON    bool   `json:"asJson"`
	Params    struct {
		DocumentID string `json:"document_id"`
	} `json:"params"`
	Headers         map[string]string `json:"headers"`
	IncludeDocument bool              `json:"includeDocument"`
}

type WorkflowRecipeView struct {
	Title string `json:"title"`
	// Steps are ordered instructions for the Paperless web UI (Workflows).
	Steps   []string        `json:"steps"`
	Trigger WorkflowTrigger `json:"trigger"`
	Action  WorkflowAction  `json:"action"`
	Notes   []string        `json:"notes"`
}

type RecipeInput struct {
	Origin       string  `json:"origin"`
	WebhookToken string  `json:"webhookToken"`
	TagName      *string `json:"tagName"`
	Secret       *string `json:"secret"`
}

// WorkflowRecipe is the exact Paperless workflow to create so new documents
// reach Kept at once. The secret is only known right after creating or rotating
// it; otherwise a placeholder is shown.
func WorkflowRecipe(in RecipeInput) *WorkflowRecipeView {
	address := WebhookURL(in.Origin, in.WebhookToken)
	secret := "<your webhook secret>"
	if in.Secret != nil {
		secret = *in.Secret
	}
	filter := " (optionally filtered to your bill tag)"
	if in.TagName != nil && *in.TagName != "" {
		filter = ` and, under Filters, require the tag "` + *in.TagName + `"`
	}
	action := WorkflowAction{Type: "Webhook", Method: "POST", URL: address, UseParams: true, AsJSON: true,
		Headers: map[string]string{secretHeaderName: secret}}
	action.Params.DocumentID = "{{ doc_id }}"
	return &WorkflowRecipeView{
		Title: "Paperless workflow for instant import",
		Steps: []string{
			"In Paperless open Workflows and add a new workflow.",
			"Add a trigger of type Document Added" + filter + ".",
			"Add an action of type Webhook.",
			"Set the URL to " + address,
			"Turn on Use parameters and Send webhook payload as JSON.",
			"Add the parameter document_id with the value {{ doc_id }}.",
			"Add the header " + secretHeaderName + " with the webhook secret.",
			"Leave Include document off. Save the workflow.",
		},
		Trigger: WorkflowTrigger{"Document Added", in.TagName},
		Action:  action,
		Notes: []string{
			"The address in the URL must be reachable from the Paperless server; replace the host if Kept is known under another name there.",
			"{{ doc_id }} is available for Document Added triggers. PAPERLESS_URL is only needed for {{ doc_url }}, not for {{ doc_id }}.",
			"If Paperless runs with PAPERLESS_WEBHOOKS_ALLOW_INTERNAL_REQUESTS=false it refuses to call private addresses. Allow internal requests or publish Kept at a public address.",
			"Paperless may send the webhook before the document is visible; Kept retries a few times automatically.",
			"Without the workflow Kept still checks for new documents every 30 minutes and on Sync now.",
			"Do not use a Document Updated trigger for this: Kept's own changes to custom fields would trigger it again.",
			"The secret is stored in plain text in Paperless and visible to users who can view workflows. Kept stores only a hash and shows the secret once.",
		},
	}
}
