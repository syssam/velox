package schema

import (
	"context"
	"errors"

	"github.com/syssam/velox"
	"github.com/syssam/velox/internal/testmodel/actor"
	"github.com/syssam/velox/schema"
	"github.com/syssam/velox/schema/edge"
	"github.com/syssam/velox/schema/field"
	"github.com/syssam/velox/schema/index"
)

// Project is a fixture of edge.Via, with Environment, EnvConfig and
// Deployment: a Project has Environments, each with one EnvConfig and many
// Deployments. Their Vias cover every pair of edge kinds a Via goes
// through. The "viewer" user does not see secret Environments and hidden
// Deployments: their Read policies hide them, so a read through a Via
// shows that both the middle entity's and the target's conditions apply.
type Project struct{ schema.Schema }

// Fields returns the column after the ID.
func (Project) Fields() []schema.Field { return []schema.Field{field.String("name")} }

// Edges returns Environments and the Vias through them: deployments
// (one-to-many, then one-to-many), configs (one-to-many, then one-to-one),
// live_environments (environments narrowed by Where), good_deployments
// (deployments narrowed by Where) and child_environments (one-to-many, then
// one-to-many to the same entity).
func (Project) Edges() []schema.Edge {
	return []schema.Edge{
		edge.To("environments", Environment.Type),
		edge.Via("deployments", "environments", "deployments"),
		edge.Via("configs", "environments", "config"),
		edge.Via("live_environments", "environments").Where(velox.FieldEQ("live", true)),
		edge.Via("good_deployments", "environments", "deployments").Where(velox.FieldEQ("ok", true)),
		edge.Via("child_environments", "environments", "children"),
	}
}

// Environment belongs to a Project, has one EnvConfig and many
// Deployments, and may have a parent Environment.
type Environment struct{ schema.Schema }

// Fields returns the columns after the ID.
func (Environment) Fields() []schema.Field {
	return []schema.Field{
		field.String("name"),
		field.Bool("live"),
		field.Bool("secret"),
		field.Int64("project_id"),
		field.Int64("parent_id").Optional().Nillable(),
	}
}

// Edges returns Project, Config, Deployments, Children and Parent;
// siblings, the Environments of its Project (many-to-one, then
// one-to-many); and the recursive Vias descendants, every Environment
// below, ancestors, every Environment above, and live_descendants, the
// live ones below.
func (Environment) Edges() []schema.Edge {
	return []schema.Edge{
		edge.From("project", Project.Type).Ref("environments").Unique().Required().Field("project_id"),
		edge.To("config", EnvConfig.Type).Unique(),
		edge.To("deployments", Deployment.Type),
		edge.To("children", Environment.Type).From("parent").Unique().Field("parent_id"),
		edge.Via("siblings", "project", "environments"),
		edge.Via("descendants", "children").Recursive(),
		edge.Via("ancestors", "parent").Recursive(),
		edge.Via("live_descendants", "children").Recursive().Where(velox.FieldEQ("live", true)),
	}
}

// Indexes returns the index on parent_id that each step of descendants
// reads by.
func (Environment) Indexes() []schema.Index {
	return []schema.Index{index.Fields("parent_id")}
}

// ErrBrokenRead is what Environment's Read policy fails with for the
// "broken" user, whose reads through an Environment fail.
var ErrBrokenRead = errors.New("testmodel: no read of environments for the broken user")

// Policy hides secret Environments from the "viewer" user, and fails for
// the "broken" user.
func (Environment) Policy() velox.Policy {
	return velox.Policy{Read: func(ctx context.Context, _ *velox.DB) (velox.Predicate, error) {
		switch actor.UserFromContext(ctx) {
		case "broken":
			return velox.Predicate{}, ErrBrokenRead
		case "viewer":
			return velox.FieldEQ("secret", false), nil
		}
		return velox.Allow(), nil
	}}
}

// EnvConfig is the one-to-one config of an Environment.
type EnvConfig struct{ schema.Schema }

// Fields returns the columns after the ID.
func (EnvConfig) Fields() []schema.Field {
	return []schema.Field{field.String("region"), field.Int64("environment_id").Unique()}
}

// Edges returns Environment, and project, its Environment's Project
// (one-to-one, then many-to-one).
func (EnvConfig) Edges() []schema.Edge {
	return []schema.Edge{
		edge.From("environment", Environment.Type).Ref("config").Unique().Required().Field("environment_id"),
		edge.Via("project", "environment", "project"),
	}
}

// Deployment belongs to an Environment.
type Deployment struct{ schema.Schema }

// Fields returns the columns after the ID.
func (Deployment) Fields() []schema.Field {
	return []schema.Field{
		field.String("version"),
		field.Bool("ok"),
		field.Bool("hidden"),
		field.Int64("environment_id"),
	}
}

// Edges returns Environment, live_environment, its Environment when that
// is live, and the Vias through it: project (many-to-one, then
// many-to-one), config (many-to-one, then one-to-one) and peers, the
// Deployments of its Environment (many-to-one, then one-to-many).
func (Deployment) Edges() []schema.Edge {
	return []schema.Edge{
		edge.From("environment", Environment.Type).Ref("deployments").Unique().Required().Field("environment_id"),
		edge.Via("live_environment", "environment").Where(velox.FieldEQ("live", true)),
		edge.Via("project", "environment", "project"),
		edge.Via("config", "environment", "config"),
		edge.Via("peers", "environment", "deployments"),
	}
}

// Policy hides hidden Deployments from the "viewer" user.
func (Deployment) Policy() velox.Policy {
	return velox.Policy{Read: func(ctx context.Context, _ *velox.DB) (velox.Predicate, error) {
		if actor.UserFromContext(ctx) == "viewer" {
			return velox.FieldEQ("hidden", false), nil
		}
		return velox.Allow(), nil
	}}
}
