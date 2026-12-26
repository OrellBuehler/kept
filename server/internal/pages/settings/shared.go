package settings

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/web"
)

type identified[T any] struct {
	ID    string
	Input T
}

// withID adds the `id` field to a form.
func withID[T any](parse func(p *form.Parser) T) func(p *form.Parser) identified[T] {
	return func(p *form.Parser) identified[T] {
		in := parse(p)
		return identified[T]{form.ID(p, "id"), in}
	}
}

func deleteAction(name string, run func(ctx context.Context, userID, id string) error) web.Action {
	return web.FormAction(name, []string{"id"}, func(p *form.Parser) string { return form.ID(p, "id") },
		func(e *web.Event, userID, id string) (web.M, error) { return web.M{"id": id}, run(e.Ctx, userID, id) })
}
