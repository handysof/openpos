package pos

import "context"

// Actor identifies the tenant, store, register, and user performing a POS action.
type Actor struct {
	TenantID   string
	StoreID    string
	RegisterID string
	UserID     string
}

type actorContextKey struct{}

// WithActor attaches actor to ctx.
func WithActor(ctx context.Context, actor Actor) context.Context {
	return context.WithValue(ctx, actorContextKey{}, actor)
}

// ActorFromContext extracts the Actor from ctx, returning a zero Actor and
// false if none was attached.
func ActorFromContext(ctx context.Context) (Actor, bool) {
	actor, ok := ctx.Value(actorContextKey{}).(Actor)
	return actor, ok
}
